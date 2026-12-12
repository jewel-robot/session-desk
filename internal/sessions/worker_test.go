package sessions

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWorkerReadsCachedRolloutWithoutRefreshing(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	source := Source{ID: "local", Home: root, Running: true, CodexDir: filepath.Join(root, "codex")}
	path := filepath.Join(source.CodexDir, "sessions", testID+".jsonl")
	line := `{"type":"event_msg","timestamp":"2026-10-29T04:00:00Z","payload":{"type":"user_message","message":"compressed body"}}` + "\n"
	writeCompressedFixture(t, path+".zst", line)
	writeFixture(t, path, strings.NewReplacer("10-29", "10-28", "compressed", "old").Replace(line))
	key := source.ID + "|codex|" + testID
	request := WorkerRequest{Action: "transcript", Source: source, Key: key}
	for range 2 {
		response, err := HandleWorker(ctx, request)
		if err != nil || len(response.Transcript.Parts) != 1 || response.Transcript.Parts[0].Text != "compressed body" {
			t.Fatalf("transcript: %+v %v", response, err)
		}
	}
	// A new rollout should only enter the snapshot on an explicit refresh.
	writeFixture(t, filepath.Join(filepath.Dir(path), "other.jsonl"), line)
	response, err := HandleWorker(ctx, WorkerRequest{Action: "search", Source: source, Query: "compressed"})
	if err != nil || len(response.Search.Hits) != 1 || response.Search.Hits[0].Key != key {
		t.Fatalf("cached search: %+v %v", response, err)
	}
	request.Action = "export"
	raw, _ := json.Marshal(request)
	var md strings.Builder
	if err := RunWorker(bytes.NewReader(raw), &md); err != nil || !strings.Contains(md.String(), "## user\n\ncompressed body") {
		t.Fatalf("cached export: %q %v", md.String(), err)
	}
	cache := filepath.Join(root, ".local", "share", "session-desk", "worker", "session-cache.json")
	if err := os.Remove(cache); err != nil {
		t.Fatal(err)
	}
	response, err = HandleWorker(ctx, WorkerRequest{Action: "search", Source: source, Query: "compressed"})
	if err != nil || len(response.Search.Hits) != 2 {
		t.Fatalf("cold search: %+v %v", response, err)
	}
}

func TestWorkerCacheKeepsCurrentAndPrevious(t *testing.T) {
	root := t.TempDir()
	versions := []string{"aaaaaaaaaaaaaaaa", "bbbbbbbbbbbbbbbb", "cccccccccccccccc", "other"}
	for i, version := range versions {
		dir := filepath.Join(root, version)
		writeFixture(t, filepath.Join(dir, "session-desk-worker"), version)
		mod := time.Unix(1000000000+int64(i)*60, 0)
		if err := os.Chtimes(dir, mod, mod); err != nil {
			t.Fatal(err)
		}
	}
	pruneWorkerCache(root, versions[0])
	for i, version := range versions {
		_, err := os.Stat(filepath.Join(root, version, "session-desk-worker"))
		if i == 1 && !os.IsNotExist(err) || i != 1 && err != nil {
			t.Fatalf("%s: %v", version, err)
		}
	}
}
