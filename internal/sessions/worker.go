package sessions

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
)

type WorkerRequest struct {
	Action    string            `json:"action"`
	Source    Source            `json:"source"`
	Key       string            `json:"key,omitempty"`
	Keys      []string          `json:"keys,omitempty"`
	Cursor    int64             `json:"cursor,omitempty"`
	Query     string            `json:"query,omitempty"`
	Provider  string            `json:"provider,omitempty"`
	EntryID   string            `json:"entry_id,omitempty"`
	Revisions map[string]string `json:"revisions,omitempty"`
}

type WorkerResponse struct {
	Snapshot   *Snapshot       `json:"snapshot,omitempty"`
	Transcript *Transcript     `json:"transcript,omitempty"`
	Search     *SearchResult   `json:"search,omitempty"`
	Plan       *DeletePlan     `json:"plan,omitempty"`
	Warnings   []string        `json:"warnings,omitempty"`
	Trash      []TrashEntry    `json:"trash,omitempty"`
	Result     *MutationResult `json:"result,omitempty"`
	Error      string          `json:"error,omitempty"`
}

func workerService(ctx context.Context, request WorkerRequest) (*Service, error) {
	if !filepath.IsAbs(request.Source.Home) {
		return nil, errors.New("WSL 用户目录无效")
	}
	config := filepath.Join(request.Source.Home, ".local", "share", "session-desk", "worker", "settings.json")
	service, err := New(Options{ConfigPath: config})
	if err != nil {
		return nil, err
	}
	source := request.Source
	service.fixed = []Source{source}
	sameSource := slices.Equal(service.view.Sources, service.fixed)
	service.view.Sources = service.fixed
	switch request.Action {
	case "transcript", "search", "export":
		// One cache row per file: the plain and compressed rollouts can coexist.
		if sameSource {
			for _, cached := range service.cache {
				session := cached.Session
				if session.SourceID != source.ID {
					continue
				}
				if old, ok := service.byKey[session.Key]; !ok || session.UpdatedAt.After(old.UpdatedAt) {
					service.byKey[session.Key] = session
				}
			}
		}
		_, found := service.byKey[request.Key]
		if len(service.byKey) == 0 || (request.Action != "search" && !found) {
			if _, err := service.Refresh(ctx); err != nil {
				return nil, err
			}
		} else if request.Action == "search" {
			for _, session := range service.byKey {
				service.view.Sessions = append(service.view.Sessions, session)
			}
			slices.SortFunc(service.view.Sessions, func(a, b Session) int { return b.UpdatedAt.Compare(a.UpdatedAt) })
		}
	}
	return service, nil
}

func HandleWorker(ctx context.Context, request WorkerRequest) (WorkerResponse, error) {
	var out WorkerResponse
	service, err := workerService(ctx, request)
	if err != nil {
		return out, err
	}
	switch request.Action {
	case "list":
		view, err := service.Refresh(ctx)
		if err != nil {
			return out, err
		}
		out.Snapshot = &view
	case "transcript":
		value, err := service.Transcript(ctx, request.Key, request.Cursor)
		if err != nil {
			return out, err
		}
		out.Transcript = &value
	case "search":
		value := service.Search(ctx, request.Query, request.Provider, request.Source.ID)
		out.Search = &value
	case "preview":
		value, err := service.PrepareDelete(ctx, request.Keys)
		if err != nil {
			return out, err
		}
		out.Plan = &value
	case "delete":
		value := service.Delete(ctx, request.Keys, request.Revisions)
		out.Result = &value
	case "trash":
		value, warnings, err := service.Trash(ctx)
		if err != nil {
			return out, err
		}
		out.Trash, out.Warnings = value, warnings
	case "restore":
		if len(request.Keys) > 0 {
			value := service.RestoreMany(ctx, request.Keys)
			out.Result = &value
		} else if err := service.Restore(ctx, request.EntryID); err != nil {
			return out, err
		}
		view := service.View()
		out.Snapshot = &view
	case "purge":
		if len(request.Keys) > 0 {
			value := service.PurgeMany(ctx, request.Keys)
			out.Result = &value
		} else if err := service.Purge(ctx, request.EntryID); err != nil {
			return out, err
		}
	default:
		return out, errors.New("WSL 操作无效")
	}
	return out, nil
}

func (s *Service) remoteSource(source Source) bool {
	return runtime.GOOS == "windows" && source.Kind == "wsl" && !s.options.Demo
}

func workerExecutable() (string, error) {
	executable, err := os.Executable()
	if err != nil {
		return "", err
	}
	path := filepath.Join(filepath.Dir(executable), "session-desk-worker")
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("请完整解压发行包，缺少 WSL 读取程序：%w", err)
	}
	hash := sha256.Sum256(data)
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	root := filepath.Join(cache, "SessionDesk", "workers")
	version := hex.EncodeToString(hash[:8])
	target := filepath.Join(root, version, "session-desk-worker")
	if stat, err := os.Stat(target); err == nil && stat.Size() == int64(len(data)) {
		return target, nil
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return "", err
	}
	if err := os.WriteFile(target, data, 0o755); err != nil {
		return "", err
	}
	pruneWorkerCache(root, version)
	return target, nil
}

func pruneWorkerCache(root, current string) {
	entries, _ := os.ReadDir(root)
	var older []os.FileInfo
	for _, entry := range entries {
		if !entry.IsDir() || entry.Name() == current || len(entry.Name()) != 16 {
			continue
		}
		if _, err := hex.DecodeString(entry.Name()); err != nil {
			continue
		}
		if info, err := entry.Info(); err == nil {
			older = append(older, info)
		}
	}
	slices.SortFunc(older, func(a, b os.FileInfo) int { return b.ModTime().Compare(a.ModTime()) })
	// Keep one previous build. Remove only the worker and its now-empty directory.
	for i := 1; i < len(older); i++ {
		dir := filepath.Join(root, older[i].Name())
		if os.Remove(filepath.Join(dir, "session-desk-worker")) == nil {
			os.Remove(dir)
		}
	}
}

func (s *Service) runWorker(ctx context.Context, request WorkerRequest, output io.Writer) error {
	s.mu.RLock()
	linuxPath := s.workerPaths[request.Source.Distro]
	executable := s.workerPath
	s.mu.RUnlock()
	if linuxPath == "" {
		var err error
		if executable == "" {
			executable, err = workerExecutable()
			if err != nil {
				return err
			}
		}
		path, err := runOutput(ctx, "wsl.exe", "--distribution", request.Source.Distro, "--exec", "wslpath", "-u", executable)
		if err != nil {
			return err
		}
		linuxPath = strings.TrimSpace(string(path))
		if !strings.HasPrefix(linuxPath, "/") || strings.ContainsAny(linuxPath, "\r\n\x00") {
			return errors.New("WSL 读取程序路径无效")
		}
		s.mu.Lock()
		s.workerPath = executable
		s.workerPaths[request.Source.Distro] = linuxPath
		s.mu.Unlock()
	}
	input, err := json.Marshal(request)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "wsl.exe", "--distribution", request.Source.Distro, "--exec", linuxPath)
	configureCommand(cmd)
	cmd.Stdin = bytes.NewReader(input)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	cmd.Stdout = output
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("WSL 操作失败：%w %s", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

func (s *Service) callWorker(ctx context.Context, request WorkerRequest) (WorkerResponse, error) {
	var out WorkerResponse
	var output bytes.Buffer
	if err := s.runWorker(ctx, request, &output); err != nil {
		return out, err
	}
	if err := json.Unmarshal(output.Bytes(), &out); err != nil {
		return out, fmt.Errorf("WSL 响应无效：%w", err)
	}
	if out.Error != "" {
		return out, errors.New(out.Error)
	}
	return out, nil
}

func RunWorker(input io.Reader, output io.Writer) error {
	var request WorkerRequest
	decoder := json.NewDecoder(io.LimitReader(input, 4*1024*1024))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		return err
	}
	// Exports write Markdown directly to stdout. Errors go to stderr and exit nonzero.
	if request.Action == "export" {
		ctx := context.Background()
		service, err := workerService(ctx, request)
		if err != nil {
			return err
		}
		return service.ExportMarkdown(ctx, request.Key, output)
	}
	response, err := HandleWorker(context.Background(), request)
	if err != nil {
		response = WorkerResponse{Error: err.Error()}
	}
	return json.NewEncoder(output).Encode(response)
}
