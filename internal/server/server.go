// Package server 实现 NetDoctor 自建测速节点（延迟/下载/上传端点）。
package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/Rjokka/Net-Doctor/internal/version"
)

const (
	// DefaultMaxDownloadBytes 是单次下载响应的默认上限（100 MiB）。
	DefaultMaxDownloadBytes = 100 << 20
	// DefaultMaxUploadBytes 是单次上传请求体的默认上限（256 MiB）。
	DefaultMaxUploadBytes = 256 << 20
	streamChunkSize       = 64 * 1024
)

// Options 是测速服务端配置。
type Options struct {
	MaxDownloadBytes int64
	MaxUploadBytes   int64
}

// Server 是自建测速节点 HTTP 服务。
type Server struct {
	opts    Options
	handler http.Handler
}

// New 创建测速服务端。
func New(opts Options) *Server {
	if opts.MaxDownloadBytes <= 0 {
		opts.MaxDownloadBytes = DefaultMaxDownloadBytes
	}
	if opts.MaxUploadBytes <= 0 {
		opts.MaxUploadBytes = DefaultMaxUploadBytes
	}
	s := &Server{opts: opts}
	mux := http.NewServeMux()
	mux.HandleFunc("/", s.handleRoot)
	mux.HandleFunc("/latency", s.handleLatency)
	mux.HandleFunc("/download", s.handleDownload)
	mux.HandleFunc("/upload", s.handleUpload)
	mux.HandleFunc("/healthz", s.handleHealth)
	s.handler = mux
	return s
}

// Handler 返回 HTTP Handler，便于测试或嵌入。
func (s *Server) Handler() http.Handler { return s.handler }

// Run 在 addr 上启动服务并阻塞，直到 ctx 取消或服务出错。
func (s *Server) Run(ctx context.Context, addr string) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("监听 %s 失败: %w", addr, err)
	}
	srv := &http.Server{
		Handler:           s.handler,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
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

func (s *Server) handleRoot(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, map[string]any{
		"name":    "NetDoctor speed server",
		"version": version.Version,
		"endpoints": map[string]string{
			"latency":  "/latency",
			"download": "/download?bytes={bytes}",
			"upload":   "/upload",
		},
		"limits": map[string]int64{
			"max_download_bytes": s.opts.MaxDownloadBytes,
			"max_upload_bytes":   s.opts.MaxUploadBytes,
		},
	})
}

func (s *Server) handleLatency(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleDownload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	n := int64(10_000_000)
	if raw := r.URL.Query().Get("bytes"); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || parsed < 0 {
			http.Error(w, "invalid bytes parameter", http.StatusBadRequest)
			return
		}
		n = parsed
	}
	if n > s.opts.MaxDownloadBytes {
		n = s.opts.MaxDownloadBytes
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Length", strconv.FormatInt(n, 10))
	if r.Method == http.MethodHead || n == 0 {
		w.WriteHeader(http.StatusOK)
		return
	}
	buf := make([]byte, streamChunkSize)
	remaining := n
	for remaining > 0 {
		chunk := int64(len(buf))
		if chunk > remaining {
			chunk = remaining
		}
		written, err := w.Write(buf[:chunk])
		if err != nil {
			return
		}
		remaining -= int64(written)
	}
}

func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if r.ContentLength > s.opts.MaxUploadBytes {
		http.Error(w, "payload too large", http.StatusRequestEntityTooLarge)
		return
	}
	n, err := io.Copy(io.Discard, io.LimitReader(r.Body, s.opts.MaxUploadBytes+1))
	if err != nil {
		http.Error(w, "read body failed", http.StatusBadRequest)
		return
	}
	if n > s.opts.MaxUploadBytes {
		http.Error(w, "payload too large", http.StatusRequestEntityTooLarge)
		return
	}
	writeJSON(w, map[string]any{"received": n})
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok"))
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}
