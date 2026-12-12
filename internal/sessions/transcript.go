package sessions

import (
	"bufio"
	"context"
	"fmt"
	"io"
)

func (s *Service) ExportMarkdown(ctx context.Context, key string, dst io.Writer) error {
	session, source, err := s.Find(key)
	if err != nil {
		return err
	}
	up, err := s.sourceRunning(ctx, source)
	if err != nil {
		return err
	}
	if !up {
		return fmt.Errorf("请先启动对应的 WSL 发行版，再刷新会话")
	}
	if s.remoteSource(source) {
		return s.runWorker(ctx, WorkerRequest{Action: "export", Source: source, Key: key}, dst)
	}

	out := bufio.NewWriterSize(dst, 64*1024)
	fmt.Fprintf(out, "# %s\n\n工具：%s\n\n工作目录：`%s`\n\n", session.Title, session.Provider, session.Cwd)
	if session.Store == "agy-summary" {
		out.WriteString("此记录保留会话摘要。可在 Antigravity CLI 中续接并查看完整对话。\n\n")
	}
	_, err = scanParts(ctx, session, func(part Part) bool {
		fmt.Fprintf(out, "## %s", part.Role)
		if part.Kind != "text" {
			fmt.Fprintf(out, " · %s", part.Kind)
		}
		if part.Name != "" {
			fmt.Fprintf(out, " · %s", part.Name)
		}
		out.WriteString("\n\n")
		out.WriteString(part.Text)
		_, writeErr := out.WriteString("\n\n")
		return writeErr == nil && ctx.Err() == nil
	})
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return out.Flush()
}

func scanParts(ctx context.Context, s Session, visit func(Part) bool) (int64, error) {
	if s.Provider == "claude" || s.Provider == "codex" {
		next, _, err := readRecords(ctx, s.Path, 0, func(r record, _ int64) bool {
			for _, part := range recordParts(r, s) {
				if !visit(part) {
					return false
				}
			}
			return true
		})
		return next, err
	}
	parts, err := storedParts(ctx, s)
	if err != nil {
		return 0, err
	}
	for i, part := range parts {
		if !visit(part) {
			return int64(i + 1), nil
		}
	}
	return int64(len(parts)), nil
}

func storedParts(ctx context.Context, s Session) ([]Part, error) {
	if s.Provider == "opencode" {
		return openCodeTranscript(ctx, s)
	}
	steps, err := readAgySteps(ctx, s.Paths)
	if err != nil {
		return nil, err
	}
	return agyParts(steps), nil
}

func providerTranscript(ctx context.Context, s Session, cursor int64) (Transcript, error) {
	if s.Provider == "claude" || s.Provider == "codex" {
		return readTranscript(ctx, s, cursor)
	}
	parts, err := storedParts(ctx, s)
	if err != nil {
		return Transcript{}, err
	}
	if cursor < 0 || cursor > int64(len(parts)) {
		return Transcript{}, unsupportedStore(s.Provider)
	}
	end := min(len(parts), int(cursor)+100)
	page := append([]Part{}, parts[int(cursor):end]...)
	return Transcript{Parts: page, NextCursor: int64(end), HasMore: end < len(parts)}, nil
}
