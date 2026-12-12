package web

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"sessiondesk/internal/buildinfo"
	"sessiondesk/internal/prefs"
	"sessiondesk/internal/update"
)

// Options carries application-level services shared by the desktop window and the browser preview.
type Options struct {
	Build       buildinfo.Info
	Preferences *prefs.Store
	Updates     *update.Checker
	// Desktop is true inside the native window.
	Desktop bool
	// Demo disables automatic update checks so demo runs and tests stay offline.
	Demo bool
	// ConfigDir and LogPath are shown in the About dialog.
	ConfigDir string
	LogPath   string
	// OpenURL opens a link in the system browser; nil in browser preview mode.
	OpenURL func(string) error
	// OpenDirectory opens a known application directory; nil in browser preview mode.
	OpenDirectory func(string) error
	// Installer installs a newer release in place; nil in browser preview mode.
	Installer *update.Installer
}

type appInfo struct {
	buildinfo.Info
	Repository  string `json:"repository"`
	Desktop     bool   `json:"desktop"`
	UpdateCheck bool   `json:"update_check"`
	ConfigDir   string `json:"config_dir"`
	LogPath     string `json:"log_path"`
	CanOpenURL  bool   `json:"can_open_url"`
	CanInstall  bool   `json:"can_install"`
}

func registerApp(mux *http.ServeMux, options Options) {
	mux.HandleFunc("GET /api/app", func(w http.ResponseWriter, r *http.Request) {
		info := appInfo{Info: options.Build, Repository: buildinfo.RepositoryURL(), Desktop: options.Desktop, ConfigDir: options.ConfigDir, LogPath: options.LogPath, CanOpenURL: options.OpenURL != nil, CanInstall: options.Installer != nil && options.Updates != nil, UpdateCheck: true}
		if options.Preferences != nil {
			info.UpdateCheck = options.Preferences.Get().AutoUpdateCheck()
		}
		respond(w, info)
	})
	mux.HandleFunc("POST /api/app/preferences", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			UpdateCheck *bool `json:"update_check"`
		}
		if !decode(w, r, &in) {
			return
		}
		if options.Preferences == nil {
			fail(w, fmt.Errorf("当前模式不支持保存偏好设置"))
			return
		}
		if err := options.Preferences.Update(func(p *prefs.Preferences) {
			if in.UpdateCheck != nil {
				value := *in.UpdateCheck
				p.UpdateCheck = &value
			}
		}); err != nil {
			fail(w, err)
			return
		}
		respond(w, map[string]bool{"ok": true})
	})
	// GET /api/update checks automatically (respecting preferences and demo mode); ?force=1 is a manual check.
	mux.HandleFunc("GET /api/update", func(w http.ResponseWriter, r *http.Request) {
		force := r.URL.Query().Get("force") == "1"
		current := options.Build.Version
		if options.Updates == nil || (!force && (options.Demo || (options.Preferences != nil && !options.Preferences.Get().AutoUpdateCheck()))) {
			respond(w, update.Result{Status: update.StatusDisabled, Current: current})
			return
		}
		respond(w, options.Updates.Check(context.WithoutCancel(r.Context()), force))
	})
	mux.HandleFunc("GET /api/update/install", func(w http.ResponseWriter, r *http.Request) {
		if options.Installer == nil {
			respond(w, update.InstallState{Phase: update.PhaseIdle})
			return
		}
		respond(w, options.Installer.State())
	})
	mux.HandleFunc("POST /api/update/install", func(w http.ResponseWriter, r *http.Request) {
		if options.Installer == nil || options.Updates == nil {
			fail(w, fmt.Errorf("当前模式不支持自动更新"))
			return
		}
		if err := options.Installer.Start(options.Updates.Check(context.WithoutCancel(r.Context()), false)); err != nil {
			fail(w, err)
			return
		}
		respond(w, options.Installer.State())
	})
	mux.HandleFunc("POST /api/app/open-directory", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Location string `json:"location"`
		}
		if !decode(w, r, &in) {
			return
		}
		if options.OpenDirectory == nil {
			fail(w, fmt.Errorf("请在桌面应用中打开目录"))
			return
		}
		// Only accept location IDs, never a file or path supplied by the client.
		var dir string
		switch in.Location {
		case "config":
			dir = options.ConfigDir
		case "logs":
			if options.LogPath != "" {
				dir = filepath.Dir(options.LogPath)
			}
		}
		if dir == "" {
			fail(w, fmt.Errorf("目录不可用"))
			return
		}
		dir, err := filepath.Abs(dir)
		if err != nil {
			fail(w, err)
			return
		}
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			fail(w, fmt.Errorf("目录不存在或无法访问"))
			return
		}
		if err := options.OpenDirectory(dir); err != nil {
			fail(w, fmt.Errorf("打开目录失败：%w", err))
			return
		}
		respond(w, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /api/open-url", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			URL string `json:"url"`
		}
		if !decode(w, r, &in) {
			return
		}
		parsed, err := url.Parse(in.URL)
		if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" || strings.ContainsAny(in.URL, "\x00\r\n") {
			fail(w, fmt.Errorf("只能打开 http 或 https 链接"))
			return
		}
		if options.OpenURL == nil {
			fail(w, fmt.Errorf("当前模式请在浏览器中打开链接"))
			return
		}
		if err := options.OpenURL(parsed.String()); err != nil {
			fail(w, fmt.Errorf("打开链接失败：%w", err))
			return
		}
		respond(w, map[string]bool{"ok": true})
	})
}
