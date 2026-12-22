package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func newTestServer(t *testing.T, opts Options) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(New(opts).Handler())
	t.Cleanup(srv.Close)
	return srv
}

func TestRootAndHealth(t *testing.T) {
	srv := newTestServer(t, Options{})
	resp, err := http.Get(srv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var info map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		t.Fatal(err)
	}
	if info["name"] != "NetDoctor speed server" {
		t.Errorf("name = %v", info["name"])
	}
	health, err := http.Get(srv.URL + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	defer health.Body.Close()
	if health.StatusCode != http.StatusOK {
		t.Errorf("healthz status = %d", health.StatusCode)
	}
}

func TestLatencyEndpoint(t *testing.T) {
	srv := newTestServer(t, Options{})
	resp, err := http.Get(srv.URL + "/latency")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Errorf("status = %d, want 204", resp.StatusCode)
	}
	post, err := http.Post(srv.URL+"/latency", "text/plain", strings.NewReader("x"))
	if err != nil {
		t.Fatal(err)
	}
	defer post.Body.Close()
	if post.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("POST latency status = %d, want 405", post.StatusCode)
	}
}

func TestDownloadEndpoint(t *testing.T) {
	srv := newTestServer(t, Options{MaxDownloadBytes: 128 * 1024})
	resp, err := http.Get(srv.URL + "/download?bytes=65536")
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK || len(data) != 65536 {
		t.Errorf("status=%d len=%d, want 200/65536", resp.StatusCode, len(data))
	}
	if resp.ContentLength != 65536 {
		t.Errorf("ContentLength = %d", resp.ContentLength)
	}

	// 超过上限时截断到上限
	resp2, err := http.Get(srv.URL + "/download?bytes=999999")
	if err != nil {
		t.Fatal(err)
	}
	data2, _ := io.ReadAll(resp2.Body)
	resp2.Body.Close()
	if len(data2) != 128*1024 {
		t.Errorf("capped len = %d, want %d", len(data2), 128*1024)
	}

	resp3, err := http.Get(srv.URL + "/download?bytes=abc")
	if err != nil {
		t.Fatal(err)
	}
	resp3.Body.Close()
	if resp3.StatusCode != http.StatusBadRequest {
		t.Errorf("invalid bytes status = %d, want 400", resp3.StatusCode)
	}
}

func TestUploadEndpoint(t *testing.T) {
	srv := newTestServer(t, Options{MaxUploadBytes: 1024 * 1024})
	payload := strings.Repeat("a", 4096)
	resp, err := http.Post(srv.URL+"/upload", "application/octet-stream", strings.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var out struct {
		Received int64 `json:"received"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if out.Received != 4096 {
		t.Errorf("received = %d, want 4096", out.Received)
	}

	get, err := http.Get(srv.URL + "/upload")
	if err != nil {
		t.Fatal(err)
	}
	get.Body.Close()
	if get.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("GET upload status = %d, want 405", get.StatusCode)
	}
}
