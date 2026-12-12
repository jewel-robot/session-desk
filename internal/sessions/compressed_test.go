package sessions

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"
)

func writeCompressedFixture(t *testing.T, path, data string) {
	t.Helper()
	encoder, err := zstd.NewWriter(nil, zstd.WithEncoderConcurrency(1))
	if err != nil {
		t.Fatal(err)
	}
	defer encoder.Close()
	writeFixture(t, path, string(encoder.EncodeAll([]byte(data), nil)))
}

func TestCodexCompressedSessionLifecycle(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	config := filepath.Join(root, "settings.json")
	source := Source{ID: "local", Name: "local", Home: root, CodexDir: filepath.Join(root, "codex"), Running: true}
	path := filepath.Join(source.CodexDir, "sessions", "2025", "12", "24", "rollout-"+testID+".jsonl.zst")
	data := `{"type":"session_meta","timestamp":"2020-01-01T00:00:00Z","payload":{"id":"` + testID + `","cwd":"/work/历史项目","git":{"branch":"main"}}}
{"type":"turn_context","payload":{"model":"old-model"}}
{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"旧会话提问"}]}}
{"type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"压缩正文搜索标记"}]}}
{"type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":1000,"output_tokens":200,"cached_input_tokens":800}}}}
`
	writeCompressedFixture(t, path, data)
	// Both representations can exist while Codex is packing a rollout.
	plain := strings.TrimSuffix(path, ".zst")
	writeFixture(t, plain, strings.Replace(data, "2020-01-01", "2019-01-01", 1))
	childID := "44444444-5555-4666-8777-888888888888"
	archived := filepath.Join(source.CodexDir, "archived_sessions", "rollout-"+childID+".jsonl.zst")
	writeCompressedFixture(t, archived, `{"type":"session_meta","timestamp":"2020-01-01T00:00:00Z","payload":{"id":"`+childID+`","forked_from_id":"`+testID+`","cwd":"/work/child"}}`+"\n")
	writeFixture(t, filepath.Join(source.CodexDir, "session_index.jsonl"), `{"id":"`+testID+`","thread_name":"历史标题"}`+"\n")
	old := time.Now().Add(-time.Hour)
	originals := map[string][]byte{}
	for _, p := range []string{path, plain, archived} {
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatal(err)
		}
		originals[p], _ = os.ReadFile(p)
	}
	s, err := New(Options{ConfigPath: config})
	if err != nil {
		t.Fatal(err)
	}
	s.fixed = []Source{source}
	view, err := s.Refresh(ctx)
	if err != nil || len(view.Warnings) != 0 || len(view.Sessions) != 2 || len(s.cache) != 3 {
		t.Fatalf("compressed discovery/deduplication: %+v %v", view, err)
	}
	key := source.ID + "|codex|" + testID
	session, _, err := s.Find(key)
	if err != nil || session.Path != path || session.Title != "历史标题" || session.Project != "历史项目" || session.Model != "old-model" || session.Messages != 2 || session.Tokens != (Tokens{Input: 1000, Output: 200, Cached: 800}) {
		t.Fatalf("compressed summary: %+v %v", session, err)
	}
	child, _, err := s.Find(source.ID + "|codex|" + childID)
	if err != nil || !child.Archived || child.ParentID != testID {
		t.Fatalf("compressed archive: %+v %v", child, err)
	}
	// Reload the persisted cache before reading the compressed copy directly.
	s, err = New(Options{ConfigPath: config})
	if err != nil {
		t.Fatal(err)
	}
	s.fixed = []Source{source}
	if _, err := s.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	page, err := s.Transcript(ctx, key, 0)
	if err != nil || len(page.Parts) != 2 || page.Parts[1].Text != "压缩正文搜索标记" {
		t.Fatalf("compressed transcript: %+v %v", page, err)
	}
	result := s.Search(ctx, "压缩正文搜索标记", "codex", source.ID)
	if len(result.Errors) != 0 || len(result.Hits) != 1 || result.Hits[0].Key != key || result.Hits[0].Excerpt == "" {
		t.Fatalf("compressed body search: %+v", result)
	}
	var parts []Part
	if _, err := scanParts(ctx, session, func(p Part) bool { parts = append(parts, p); return true }); err != nil || !reflect.DeepEqual(parts, page.Parts) {
		t.Fatalf("compressed full transcript: %+v %v", parts, err)
	}
	for p, original := range originals {
		current, err := os.ReadFile(p)
		if err != nil || !bytes.Equal(original, current) {
			t.Fatalf("browsing changed %s: %v", p, err)
		}
	}
	plan, err := s.PrepareDelete(ctx, []string{key})
	if err != nil || len(plan.Keys) != 2 || plan.Related != 1 {
		t.Fatalf("compressed deletion preview: %+v %v", plan, err)
	}
	mutation := s.Delete(ctx, plan.Keys, plan.Revisions)
	if len(mutation.Failed) != 0 || len(mutation.Done) != 2 {
		t.Fatal(mutation)
	}
	for p := range originals {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("rollout left behind: %s %v", p, err)
		}
	}
	trash, _, err := s.Trash(ctx)
	if err != nil || len(trash) != 1 {
		t.Fatalf("compressed trash: %+v %v", trash, err)
	}
	if err := s.Restore(ctx, trash[0].Key); err != nil {
		t.Fatal(err)
	}
	for p, original := range originals {
		restored, err := os.ReadFile(p)
		if err != nil || !bytes.Equal(original, restored) {
			t.Fatalf("compressed restore changed %s: %v", p, err)
		}
	}
	// Once packing finishes, the cached plain file must yield to the packed one.
	if err := os.Remove(plain); err != nil {
		t.Fatal(err)
	}
	if view, err := s.Refresh(ctx); err != nil || len(view.Sessions) != 2 {
		t.Fatalf("compressed cache refresh: %+v %v", view, err)
	}
	if session, _, err := s.Find(key); err != nil || session.Path != path {
		t.Fatalf("compressed rollout missing after packing: %+v %v", session, err)
	}
}

func TestCompressedTranscriptPagination(t *testing.T) {
	for _, textSize := range []int{10, 12000} {
		t.Run(fmt.Sprint(textSize), func(t *testing.T) {
			var data strings.Builder
			for i := 0; i < 205; i++ {
				line, _ := json.Marshal(map[string]any{"type": "event_msg", "payload": map[string]string{"type": "user_message", "message": fmt.Sprintf("%d %s", i, strings.Repeat("文", textSize))}})
				data.Write(line)
				data.WriteString("\r\n")
			}
			data.WriteString("invalid record\r\n")
			data.WriteString(`{"type":"event_msg","payload":`)
			plain := filepath.Join(t.TempDir(), "rollout.jsonl")
			compressed := plain + ".zst"
			writeFixture(t, plain, data.String())
			writeCompressedFixture(t, compressed, data.String())
			var cursor int64
			var count, pages int
			for {
				want, err := readTranscript(context.Background(), Session{Provider: "codex", Path: plain}, cursor)
				if err != nil {
					t.Fatal(err)
				}
				got, err := readTranscript(context.Background(), Session{Provider: "codex", Path: compressed}, cursor)
				if err != nil || !reflect.DeepEqual(got, want) {
					t.Fatalf("page %d differs: compressed parts=%d cursor=%d more=%v, plain parts=%d cursor=%d more=%v, err=%v", pages, len(got.Parts), got.NextCursor, got.HasMore, len(want.Parts), want.NextCursor, want.HasMore, err)
				}
				count += len(got.Parts)
				pages++
				if !got.HasMore {
					break
				}
				if got.NextCursor <= cursor || pages > 10 {
					t.Fatal("compressed pagination did not advance")
				}
				cursor = got.NextCursor
			}
			if count != 205 || pages < 3 {
				t.Fatalf("lost compressed messages: count=%d pages=%d", count, pages)
			}
			session := Session{SourceID: "local", Key: "test", Provider: "codex", Path: compressed}
			s := &Service{view: Snapshot{Sources: []Source{{ID: "local", Running: true}}}, byKey: map[string]Session{"test": session}}
			var md strings.Builder
			if err := s.ExportMarkdown(context.Background(), session.Key, &md); err != nil {
				t.Fatal(err)
			}
			if strings.Count(md.String(), "## user\n\n") != count || !strings.Contains(md.String(), "\n\n204 文") {
				t.Fatal("incomplete compressed export")
			}
			for _, cursor := range []int64{-1, int64(data.Len() + 1)} {
				if _, err := readTranscript(context.Background(), Session{Provider: "codex", Path: compressed}, cursor); err == nil {
					t.Fatalf("invalid compressed cursor accepted: %d", cursor)
				}
			}
		})
	}
}

func TestCompressedRecordsRejectCorruptionAndHonorCancellation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rollout.jsonl.zst")
	writeCompressedFixture(t, path, `{"type":"event_msg","payload":{"type":"user_message","message":"正文"}}`+"\n")
	valid, _ := os.ReadFile(path)
	for name, data := range map[string][]byte{"invalid": []byte("not zstd"), "truncated": valid[:len(valid)-2]} {
		t.Run(name, func(t *testing.T) {
			writeFixture(t, path, string(data))
			if _, _, err := readRecords(context.Background(), path, 0, func(record, int64) bool { return true }); err == nil {
				t.Fatal("corrupt compressed rollout accepted")
			}
		})
	}
	writeFixture(t, path, string(valid))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := readRecords(ctx, path, 1, func(record, int64) bool { return true }); err != context.Canceled {
		t.Fatalf("canceled compressed read: %v", err)
	}
}
