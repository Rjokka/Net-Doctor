// Package web 实现 NetDoctor 本地 Web 服务（API + SSE + 嵌入前端静态资源）。
package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	webassets "github.com/Rjokka/Net-Doctor/web"

	"github.com/Rjokka/Net-Doctor/internal/check"
	"github.com/Rjokka/Net-Doctor/internal/config"
	"github.com/Rjokka/Net-Doctor/internal/diagnose"
	"github.com/Rjokka/Net-Doctor/internal/infer"
	"github.com/Rjokka/Net-Doctor/internal/report"
	"github.com/Rjokka/Net-Doctor/internal/speed"
	"github.com/Rjokka/Net-Doctor/internal/store"
	"github.com/Rjokka/Net-Doctor/internal/version"
)

// Settings 是 Web 设置页可修改的配置。
type Settings struct {
	Nodes         []config.NodeConfig `json:"nodes"`
	UploadEnabled bool                `json:"upload_enabled"`
	ShowSensitive bool                `json:"show_sensitive"`
}

// Options 是 Web 服务配置。
type Options struct {
	Config       *config.Config
	Store        *store.Store
	SettingsPath string
	StaticFS     fs.FS
	// CheckRunner 可在测试中替换 check.Run。
	CheckRunner func(ctx context.Context, opts check.Options) (*report.Report, error)
}

// Server 是本地 Web 服务。
type Server struct {
	cfg          *config.Config
	store        *store.Store
	settingsPath string
	staticFS     fs.FS
	checkRunner  func(ctx context.Context, opts check.Options) (*report.Report, error)
	jobs         *jobManager

	mu       sync.RWMutex
	settings Settings

	mux *http.ServeMux
}

type checkRequest struct {
	Upload          *bool   `json:"upload,omitempty"`
	DurationSeconds float64 `json:"duration_seconds,omitempty"`
	Connections     int     `json:"connections,omitempty"`
	PublicInfo      *bool   `json:"public_info,omitempty"`
}

// New 创建本地 Web 服务。
func New(opts Options) (*Server, error) {
	cfg := opts.Config
	if cfg == nil {
		cfg = config.Default()
	}
	st := opts.Store
	if st == nil {
		var err error
		st, err = store.Default()
		if err != nil {
			return nil, err
		}
	}
	settingsPath := opts.SettingsPath
	if settingsPath == "" {
		dir, err := os.UserConfigDir()
		if err != nil {
			return nil, fmt.Errorf("无法确定用户配置目录: %w", err)
		}
		settingsPath = filepath.Join(dir, "net-doctor", "web-settings.json")
	}
	staticFS := opts.StaticFS
	if staticFS == nil {
		staticFS = webassets.FS()
	}
	runner := opts.CheckRunner
	if runner == nil {
		runner = check.Run
	}
	s := &Server{
		cfg:          cfg,
		store:        st,
		settingsPath: settingsPath,
		staticFS:     staticFS,
		checkRunner:  runner,
		jobs:         newJobManager(),
		settings: Settings{
			Nodes:         append([]config.NodeConfig(nil), cfg.Speed.Nodes...),
			UploadEnabled: cfg.Speed.UploadEnabled,
			ShowSensitive: false,
		},
	}
	s.loadSettings()
	s.mux = http.NewServeMux()
	s.mux.HandleFunc("/api/", s.handleAPI)
	s.mux.HandleFunc("/", s.handleStatic)
	return s, nil
}

// Handler 返回 HTTP Handler。
func (s *Server) Handler() http.Handler { return s.mux }

// Run 启动本地 Web 服务并阻塞，直到 ctx 取消或出错。
func (s *Server) Run(ctx context.Context, addr string) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("监听 %s 失败: %w", addr, err)
	}
	srv := &http.Server{
		Handler:           s.mux,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.Serve(ln)
	}()
	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
		return nil
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

func (s *Server) loadSettings() {
	data, err := os.ReadFile(s.settingsPath)
	if err != nil {
		return
	}
	var loaded Settings
	if err := json.Unmarshal(data, &loaded); err != nil {
		return
	}
	if len(loaded.Nodes) > 0 {
		s.settings.Nodes = loaded.Nodes
	}
	s.settings.UploadEnabled = loaded.UploadEnabled
	s.settings.ShowSensitive = loaded.ShowSensitive
}

func (s *Server) getSettings() Settings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := Settings{
		Nodes:         append([]config.NodeConfig(nil), s.settings.Nodes...),
		UploadEnabled: s.settings.UploadEnabled,
		ShowSensitive: s.settings.ShowSensitive,
	}
	return out
}

func (s *Server) validateSettings(st Settings) error {
	cfg := *s.cfg
	cfg.Speed.Nodes = st.Nodes
	cfg.Speed.UploadEnabled = st.UploadEnabled
	return cfg.Speed.Validate()
}

func (s *Server) saveSettings(st Settings) error {
	if err := s.validateSettings(st); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.settingsPath), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(s.settingsPath, data, 0o600); err != nil {
		return err
	}
	s.mu.Lock()
	s.settings = Settings{
		Nodes:         append([]config.NodeConfig(nil), st.Nodes...),
		UploadEnabled: st.UploadEnabled,
		ShowSensitive: st.ShowSensitive,
	}
	s.mu.Unlock()
	return nil
}

func (s *Server) handleAPI(w http.ResponseWriter, r *http.Request) {
	p := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api"), "/")
	parts := []string{}
	if p != "" {
		parts = strings.Split(p, "/")
	}
	if len(parts) == 0 {
		writeError(w, http.StatusNotFound, "未知 API")
		return
	}
	switch parts[0] {
	case "version":
		if r.Method != http.MethodGet {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"version": version.Version, "commit": version.Commit, "build_date": version.Date,
			"go_version": runtime.Version(), "os": runtime.GOOS, "arch": runtime.GOARCH,
		})
	case "healthz":
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	case "settings":
		s.handleSettings(w, r)
	case "check":
		s.handleCheck(w, r, parts)
	case "history":
		s.handleHistory(w, r, parts)
	case "compare":
		s.handleCompare(w, r)
	case "report":
		s.handleReport(w, r, parts)
	default:
		writeError(w, http.StatusNotFound, "未知 API")
	}
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, s.getSettings())
	case http.MethodPut, http.MethodPost:
		var st Settings
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&st); err != nil {
			writeError(w, http.StatusBadRequest, "解析设置失败: "+err.Error())
			return
		}
		if err := s.saveSettings(st); err != nil {
			writeError(w, http.StatusBadRequest, "设置校验失败: "+err.Error())
			return
		}
		writeJSON(w, http.StatusOK, s.getSettings())
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleCheck(w http.ResponseWriter, r *http.Request, parts []string) {
	if len(parts) == 1 {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var req checkRequest
		if r.Body != nil {
			if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
				writeError(w, http.StatusBadRequest, "解析请求失败: "+err.Error())
				return
			}
		}
		id := s.startCheck(req)
		writeJSON(w, http.StatusOK, map[string]any{"id": id})
		return
	}
	if len(parts) != 3 {
		writeError(w, http.StatusNotFound, "未知 API")
		return
	}
	id, action := parts[1], parts[2]
	j := s.jobs.get(id)
	if j == nil {
		writeError(w, http.StatusNotFound, "任务不存在或已过期")
		return
	}
	switch action {
	case "events":
		if r.Method != http.MethodGet {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		s.serveJobEvents(w, r, j)
	case "cancel":
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		j.cancelJob()
		writeJSON(w, http.StatusOK, map[string]any{"id": id, "cancelled": true})
	default:
		writeError(w, http.StatusNotFound, "未知 API")
	}
}

func (s *Server) startCheck(req checkRequest) string {
	settings := s.getSettings()
	ctx, cancel := context.WithCancel(context.Background())
	id := report.NewID(time.Now())
	j := newJob(id, cancel)
	s.jobs.add(j)

	opts := s.buildCheckOptions(settings, req)
	opts.Progress = func(ev check.ProgressEvent) {
		j.publish("progress", ev)
	}
	go func() {
		defer cancel()
		rep, err := s.checkRunner(ctx, opts)
		if rep == nil {
			msg := "体检失败"
			if err != nil {
				msg = err.Error()
			}
			j.publish("error", map[string]any{"message": msg})
			j.markDone()
			return
		}
		saveWarning := ""
		if s.cfg.Check.SaveHistory {
			if err := s.store.Save(rep); err != nil {
				saveWarning = err.Error()
			}
		}
		out := s.maskForOutput(rep, s.getSettings().ShowSensitive)
		payload := map[string]any{
			"report":    out,
			"cancelled": rep.Cancelled,
		}
		if saveWarning != "" {
			payload["save_warning"] = saveWarning
		}
		if err != nil && !rep.Cancelled {
			payload["error"] = err.Error()
		}
		j.publish("done", payload)
		j.markDone()
	}()
	return id
}

func (s *Server) serveJobEvents(w http.ResponseWriter, r *http.Request, j *job) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "当前连接不支持 SSE")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, ": connected\n\n")
	flusher.Flush()

	ch := make(chan jobEvent, 256)
	j.mu.Lock()
	replay := append([]jobEvent(nil), j.events...)
	done := j.done
	if !done {
		j.subs[ch] = struct{}{}
	}
	j.mu.Unlock()
	defer func() {
		j.mu.Lock()
		delete(j.subs, ch)
		j.mu.Unlock()
	}()

	writeEvent := func(ev jobEvent) bool {
		data, err := json.Marshal(ev.Data)
		if err != nil {
			return true
		}
		if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Name, data); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}
	for _, ev := range replay {
		if !writeEvent(ev) {
			return
		}
	}
	if done {
		return
	}
	for {
		select {
		case <-r.Context().Done():
			return
		case ev := <-ch:
			if !writeEvent(ev) {
				return
			}
			if ev.Name == "done" || ev.Name == "error" {
				return
			}
		}
	}
}

func (s *Server) maskForOutput(rep *report.Report, showSensitive bool) *report.Report {
	if showSensitive {
		return report.Unmasked(rep)
	}
	return report.Mask(rep)
}

func (s *Server) showSensitiveFromRequest(r *http.Request) bool {
	if q := r.URL.Query().Get("show_sensitive"); q != "" {
		return q == "1" || strings.EqualFold(q, "true")
	}
	return s.getSettings().ShowSensitive
}

func (s *Server) handleHistory(w http.ResponseWriter, r *http.Request, parts []string) {
	if len(parts) == 1 {
		if r.Method != http.MethodGet {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		items, err := s.store.List()
		if err != nil {
			writeError(w, http.StatusInternalServerError, "读取历史失败: "+err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items})
		return
	}
	if len(parts) != 2 {
		writeError(w, http.StatusNotFound, "未知 API")
		return
	}
	id := parts[1]
	if id == "latest" && r.Method == http.MethodGet {
		items, err := s.store.List()
		if err != nil {
			writeError(w, http.StatusInternalServerError, "读取历史失败: "+err.Error())
			return
		}
		if len(items) == 0 {
			writeError(w, http.StatusNotFound, "没有历史报告")
			return
		}
		id = items[0].ID
	}
	switch r.Method {
	case http.MethodGet:
		rep, err := s.store.Get(id)
		if err != nil {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, s.maskForOutput(rep, s.showSensitiveFromRequest(r)))
	case http.MethodDelete:
		if err := s.store.Delete(id); err != nil {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"deleted": id})
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleCompare(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	a := r.URL.Query().Get("a")
	b := r.URL.Query().Get("b")
	if a == "" || b == "" {
		writeError(w, http.StatusBadRequest, "需要 a 与 b 两个报告 ID")
		return
	}
	repA, err := s.store.Get(a)
	if err != nil {
		writeError(w, http.StatusNotFound, "读取报告 a 失败: "+err.Error())
		return
	}
	repB, err := s.store.Get(b)
	if err != nil {
		writeError(w, http.StatusNotFound, "读取报告 b 失败: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, store.Compare(repA, repB))
}

func (s *Server) handleReport(w http.ResponseWriter, r *http.Request, parts []string) {
	if r.Method != http.MethodGet || len(parts) != 2 {
		writeError(w, http.StatusNotFound, "未知 API")
		return
	}
	id := parts[1]
	if id == "latest" {
		items, err := s.store.List()
		if err != nil || len(items) == 0 {
			writeError(w, http.StatusNotFound, "没有历史报告")
			return
		}
		id = items[0].ID
	}
	rep, err := s.store.Get(id)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	format := r.URL.Query().Get("format")
	if format == "" {
		format = "md"
	}
	rep = s.maskForOutput(rep, s.showSensitiveFromRequest(r))
	data, err := report.Render(format, rep)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ext := format
	contentType := "text/markdown; charset=utf-8"
	switch strings.ToLower(format) {
	case "json":
		contentType = "application/json; charset=utf-8"
		ext = "json"
	case "md", "markdown":
		contentType = "text/markdown; charset=utf-8"
		ext = "md"
	case "html":
		contentType = "text/html; charset=utf-8"
		ext = "html"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="netdoctor-report-%s.%s"`, id, ext))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if p == "" || p == "." {
		p = "index.html"
	}
	data, err := fs.ReadFile(s.staticFS, p)
	if err != nil {
		if path.Ext(p) != "" {
			http.NotFound(w, r)
			return
		}
		data, err = fs.ReadFile(s.staticFS, "index.html")
		if err != nil {
			http.Error(w, "前端资源未构建", http.StatusInternalServerError)
			return
		}
		p = "index.html"
	}
	ctype := mime.TypeByExtension(path.Ext(p))
	if ctype == "" {
		ctype = http.DetectContentType(data)
	}
	w.Header().Set("Content-Type", ctype)
	if strings.HasPrefix(p, "assets/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(data)
	}
}

func (s *Server) buildCheckOptions(settings Settings, req checkRequest) check.Options {
	cfg := *s.cfg
	cfg.Speed.Nodes = append([]config.NodeConfig(nil), settings.Nodes...)
	cfg.Speed.UploadEnabled = settings.UploadEnabled
	upload := settings.UploadEnabled
	if req.Upload != nil {
		upload = *req.Upload
	}
	if req.DurationSeconds > 0 {
		cfg.Speed.Duration = config.Duration(time.Duration(req.DurationSeconds * float64(time.Second)))
	}
	if req.Connections > 0 {
		cfg.Speed.Connections = req.Connections
	}
	if req.PublicInfo != nil {
		cfg.Diagnose.PublicInfo.Enabled = *req.PublicInfo
	}
	d := cfg.Diagnose
	resolvers := make([]diagnose.ResolverOption, 0, len(d.DNS.PublicResolvers))
	for _, r := range d.DNS.PublicResolvers {
		resolvers = append(resolvers, diagnose.ResolverOption{Name: r.Name, Address: r.Address, Region: r.Region})
	}
	nodes := make([]speed.Node, 0, len(settings.Nodes))
	for _, n := range settings.Nodes {
		nodes = append(nodes, speed.Node{Name: n.Name, LatencyURL: n.LatencyURL, DownloadURL: n.DownloadURL, UploadURL: n.UploadURL})
	}
	diagOpts := diagnose.Options{
		DNS: diagnose.DNSOptions{
			Timeout: d.DNS.Timeout.Std(), SlowThreshold: d.DNS.SlowThreshold.Std(),
			DomesticDomains: append([]string(nil), d.DNS.Domains.Domestic...),
			ForeignDomains:  append([]string(nil), d.DNS.Domains.Foreign...),
			Resolvers:       resolvers,
		},
		Proxy: diagnose.ProxyOptions{
			CommonPorts:      append([]int(nil), d.Proxy.CommonPorts...),
			PortProbeTimeout: d.Proxy.PortProbeTimeout.Std(), DetectProcesses: d.Proxy.DetectProcesses,
		},
		Connections: diagnose.ConnectionsOptions{
			WarnThreshold: d.Connections.WarnThreshold, CriticalThreshold: d.Connections.CriticalThreshold, TopN: d.Connections.TopN,
		},
		Route: diagnose.RouteOptions{
			MaxHops: d.Route.TracerouteMaxHops, Timeout: d.Route.TracerouteTimeout.Std(),
			HopLatencyWarn: d.Route.HopLatencyWarn.Std(), Target: d.Route.Target,
		},
		Bufferbloat: diagnose.BufferbloatOptions{
			IdleProbes: d.Bufferbloat.IdleProbes, LoadProbes: d.Bufferbloat.LoadProbes,
			LoadDuration: d.Bufferbloat.LoadDuration.Std(), Connections: d.Bufferbloat.Connections,
			ModerateDeltaMs: d.Bufferbloat.ModerateDeltaMs, SevereDeltaMs: d.Bufferbloat.SevereDeltaMs,
			ChunkBytes: cfg.Speed.ChunkSize, ProbeTimeout: d.DNS.Timeout.Std(), UseEnvProxy: cfg.Speed.UseEnvProxy,
		},
		PublicInfo: diagnose.PublicInfoOptions{Enabled: d.PublicInfo.Enabled, URL: d.PublicInfo.URL},
		WiFi:       diagnose.WiFiThresholds{WeakSignalDBm: d.WiFi.WeakSignalDBm, FairSignalDBm: d.WiFi.FairSignalDBm},
		Wired:      diagnose.WiredThresholds{SlowLinkMbps: d.Wired.SlowLinkMbps},
		Nodes:      nodes,
	}
	speedOpts := speed.Options{
		Duration: cfg.Speed.Duration.Std(), Warmup: cfg.Speed.Warmup.Std(), Connections: cfg.Speed.Connections,
		SingleCompare: cfg.Speed.SingleConnectionCompare, Download: true, Upload: upload,
		ChunkBytes: cfg.Speed.ChunkSize, UploadChunkBytes: cfg.Speed.UploadChunkSize,
		SampleInterval: cfg.Speed.SampleInterval.Std(), NodeSelectTimeout: cfg.Speed.NodeSelectTimeout.Std(),
		UseEnvProxy: cfg.Speed.UseEnvProxy, Nodes: nodes,
		Latency: speed.LatencyOptions{
			Count: cfg.Speed.Latency.Count, Interval: cfg.Speed.Latency.Interval.Std(),
			Timeout: cfg.Speed.Latency.Timeout.Std(), MaxConsecutiveFailures: cfg.Speed.Latency.MaxConsecutiveFailures,
			IncludeGateway: cfg.Speed.Latency.IncludeGateway,
			CustomTargets: func() []speed.CustomTarget {
				var out []speed.CustomTarget
				for _, t := range cfg.Speed.Latency.CustomTargets {
					out = append(out, speed.CustomTarget{Name: t.Name, URL: t.URL})
				}
				return out
			}(),
		},
		ToolVersion: version.Version,
		UserAgent:   version.UserAgent(),
	}
	return check.Options{
		Diagnose: diagOpts,
		Speed:    speedOpts,
		Thresholds: infer.Thresholds{
			WiFiWeakDBm: d.WiFi.WeakSignalDBm, WiFiFairDBm: d.WiFi.FairSignalDBm,
			WiredSlowMbps:         d.Wired.SlowLinkMbps,
			BufferbloatModerateMs: float64(d.Bufferbloat.ModerateDeltaMs), BufferbloatSevereMs: float64(d.Bufferbloat.SevereDeltaMs),
			LossWarnPct: 5, LossCriticalPct: 20, GatewayLatencyHighMs: 50, PublicLatencyHighMs: 150, PublicP95HighMs: 300,
			ConnectionsWarn: d.Connections.WarnThreshold, ConnectionsCritical: d.Connections.CriticalThreshold,
			SingleToMultiRatioWarn: 0.5, WiredMeasuredMinMbps: 80, WiredMeasuredMaxMbps: 115,
		},
		ToolVersion: version.Version,
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"error": msg})
}

var _ = strconv.Itoa
