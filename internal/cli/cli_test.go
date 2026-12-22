package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Rjokka/Net-Doctor/internal/speed"
	"github.com/Rjokka/Net-Doctor/internal/version"
)

func noEnv(string) string { return "" }

func newTestNode(t *testing.T, stream bool) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/lat", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("/down", func(w http.ResponseWriter, r *http.Request) {
		if stream {
			for {
				if _, err := w.Write(make([]byte, 16*1024)); err != nil {
					return
				}
				select {
				case <-r.Context().Done():
					return
				default:
				}
			}
		}
		n := 64 * 1024
		if raw := r.URL.Query().Get("bytes"); raw != "" {
			if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 && parsed <= 1<<20 {
				n = parsed
			}
		}
		_, _ = w.Write(make([]byte, n))
	})
	mux.HandleFunc("/up", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func writeTestConfig(t *testing.T, nodeURL string, extra string) string {
	t.Helper()
	content := fmt.Sprintf(`
speed:
  duration: 200ms
  warmup: 50ms
  connections: 2
  single_connection_compare: true
  upload_enabled: false
  use_env_proxy: false
  chunk_size: 65536
  upload_chunk_size: 65536
  sample_interval: 50ms
  node_select_timeout: 2s
  latency:
    count: 2
    interval: 5ms
    timeout: 500ms
    max_consecutive_failures: 2
    include_gateway: false
  nodes:
    - name: local-test
      latency_url: %q
      download_url: %q
      upload_url: %q
%s`, nodeURL+"/lat", nodeURL+"/down?bytes={bytes}", nodeURL+"/up", extra)
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func runCLI(args ...string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	code := run(args, &stdout, &stderr, noEnv)
	return code, stdout.String(), stderr.String()
}

func TestVersionHuman(t *testing.T) {
	code, out, errOut := runCLI("version")
	if code != ExitOK {
		t.Fatalf("exit code = %d, stderr = %s", code, errOut)
	}
	if !strings.Contains(out, "NetDoctor") || !strings.Contains(out, version.Version) {
		t.Errorf("version 输出异常: %q", out)
	}
}

func TestVersionJSON(t *testing.T) {
	code, out, errOut := runCLI("version", "--json")
	if code != ExitOK {
		t.Fatalf("exit code = %d, stderr = %s", code, errOut)
	}
	var info map[string]string
	if err := json.Unmarshal([]byte(out), &info); err != nil {
		t.Fatalf("JSON 解析失败: %v\n%s", err, out)
	}
	if info["version"] != version.Version {
		t.Errorf("version = %q, want %q", info["version"], version.Version)
	}
	if info["os"] == "" || info["arch"] == "" || info["go_version"] == "" {
		t.Errorf("版本 JSON 缺少环境信息: %v", info)
	}
}

func TestRootHelpAndUnknownCommand(t *testing.T) {
	code, out, _ := runCLI("help")
	if code != ExitOK || !strings.Contains(out, "speed") || !strings.Contains(out, "只诊断") {
		t.Errorf("help 输出异常: code=%d out=%q", code, out)
	}
	code, out, _ = runCLI()
	if code != ExitOK || !strings.Contains(out, "NetDoctor") {
		t.Errorf("无参数应打印帮助: code=%d out=%q", code, out)
	}
	code, _, errOut := runCLI("nope")
	if code != ExitUsage || !strings.Contains(errOut, "未知命令") {
		t.Errorf("未知命令应返回用法错误: code=%d stderr=%q", code, errOut)
	}
}

func TestGlobalFlagsBeforeSubcommand(t *testing.T) {
	code, out, errOut := runCLI("--json", "version")
	if code != ExitOK {
		t.Fatalf("exit code = %d, stderr = %s", code, errOut)
	}
	var info map[string]string
	if err := json.Unmarshal([]byte(out), &info); err != nil {
		t.Fatalf("全局 --json 未生效: %v\n%s", err, out)
	}

	srv := newTestNode(t, false)
	cfg := writeTestConfig(t, srv.URL, "")
	code, out, errOut = runCLI("--json", "--config", cfg, "speed", "--download=false", "--duration", "200ms")
	if code != ExitOK {
		t.Fatalf("exit code = %d, stderr = %s\nstdout = %s", code, errOut, out)
	}
	var res speed.Result
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("全局 --config/--json 未生效: %v\n%s", err, out)
	}
	if res.Node.Name != "local-test" || res.Latency == nil {
		t.Errorf("全局参数传递异常: node=%q latency=%+v", res.Node.Name, res.Latency)
	}
}

func TestRootHelpWithGlobalFlags(t *testing.T) {
	code, out, errOut := runCLI("--json", "--help")
	if code != ExitOK {
		t.Fatalf("exit code = %d, want %d (stderr=%q)", code, ExitOK, errOut)
	}
	if !strings.Contains(out, "NetDoctor") {
		t.Errorf("帮助应输出到 stdout: %q", out)
	}
	if strings.TrimSpace(errOut) != "" {
		t.Errorf("帮助请求不应向 stderr 输出错误: %q", errOut)
	}
}

func TestSpeedHelp(t *testing.T) {
	code, out, _ := runCLI("speed", "--help")
	if code != ExitOK {
		t.Fatalf("exit code = %d", code)
	}
	for _, want := range []string{"--download", "--upload", "--duration", "--connections", "--json"} {
		if !strings.Contains(out, want) {
			t.Errorf("speed 帮助缺少 %q:\n%s", want, out)
		}
	}
}

func TestSpeedFlagValidation(t *testing.T) {
	tests := []struct {
		name string
		args []string
		code int
	}{
		{"connections 为 0", []string{"speed", "--connections", "0"}, ExitError},
		{"connections 过大", []string{"speed", "--connections", "100"}, ExitError},
		{"duration 为 0", []string{"speed", "--duration", "0s"}, ExitError},
		{"位置参数", []string{"speed", "extra"}, ExitUsage},
		{"负超时", []string{"speed", "--timeout", "-1s"}, ExitUsage},
		{"配置文件不存在", []string{"speed", "--config", "/nonexistent/net-doctor.yaml"}, ExitError},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			code, _, _ := runCLI(tc.args...)
			if code != tc.code {
				t.Errorf("exit code = %d, want %d", code, tc.code)
			}
		})
	}
}

func TestSpeedEndToEndJSON(t *testing.T) {
	srv := newTestNode(t, false)
	cfg := writeTestConfig(t, srv.URL, "")

	code, out, errOut := runCLI("speed", "--config", cfg, "--json", "--duration", "200ms", "--connections", "2", "--upload")
	if code != ExitOK {
		t.Fatalf("exit code = %d, stderr = %s\nstdout = %s", code, errOut, out)
	}
	if strings.TrimSpace(errOut) != "" {
		t.Errorf("--json 模式下 stderr 应为空，got %q", errOut)
	}
	var res speed.Result
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("JSON 解析失败: %v\n%s", err, out)
	}
	if res.SchemaVersion != speed.SchemaVersion {
		t.Errorf("schema_version = %d, want %d", res.SchemaVersion, speed.SchemaVersion)
	}
	if res.Node.Name != "local-test" {
		t.Errorf("node = %q, want local-test", res.Node.Name)
	}
	if res.Latency == nil || len(res.Latency.Targets) != 1 {
		t.Fatalf("延迟结果异常: %+v", res.Latency)
	}
	if res.Latency.Targets[0].Received != 2 {
		t.Errorf("公共节点应收到 2 次探测: %+v", res.Latency.Targets[0])
	}
	if res.Download == nil || res.Download.Multi.Connections != 2 || res.Download.Multi.Bytes <= 0 {
		t.Fatalf("下载结果异常: %+v", res.Download)
	}
	if res.Download.Single == nil || res.Download.Single.Connections != 1 {
		t.Fatalf("单连接对比结果异常: %+v", res.Download.Single)
	}
	if res.Upload == nil || res.Upload.Connections != 2 || res.Upload.Bytes <= 0 {
		t.Fatalf("上传结果异常: %+v", res.Upload)
	}
	if len(res.Failures) != 0 {
		t.Errorf("不应有失败项: %v", res.Failures)
	}
	if len(res.Warnings) != 0 {
		t.Errorf("不应有警告: %v", res.Warnings)
	}
}

func TestSpeedEndToEndHuman(t *testing.T) {
	srv := newTestNode(t, false)
	cfg := writeTestConfig(t, srv.URL, "")

	code, out, errOut := runCLI("speed", "--config", cfg, "--no-color", "--duration", "200ms", "--connections", "2", "--upload")
	if code != ExitOK {
		t.Fatalf("exit code = %d, stderr = %s", code, errOut)
	}
	if strings.Contains(out, "\x1b[") {
		t.Error("--no-color 下不应包含 ANSI 转义序列")
	}
	for _, want := range []string{"延迟 / 抖动 / 丢包", "下载", "上传", "单连接/多连接", "Mbps", "local-test"} {
		if !strings.Contains(out, want) {
			t.Errorf("人类可读输出缺少 %q:\n%s", want, out)
		}
	}
	if !strings.Contains(errOut, "[节点]") || !strings.Contains(errOut, "[下载]") || !strings.Contains(errOut, "[上传]") {
		t.Errorf("进度输出应写入 stderr: %q", errOut)
	}
}

func TestSpeedUploadDisabledByDefault(t *testing.T) {
	srv := newTestNode(t, false)
	cfg := writeTestConfig(t, srv.URL, "")

	code, out, errOut := runCLI("speed", "--config", cfg, "--json", "--download=false", "--duration", "200ms")
	if code != ExitOK {
		t.Fatalf("exit code = %d, stderr = %s", code, errOut)
	}
	var res speed.Result
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("JSON 解析失败: %v\n%s", err, out)
	}
	if res.Download != nil {
		t.Errorf("--download=false 时不应有下载结果: %+v", res.Download)
	}
	if res.Upload != nil {
		t.Errorf("上传默认关闭，不应有上传结果: %+v", res.Upload)
	}
	if res.Latency == nil {
		t.Error("延迟结果不应为空")
	}
}

func TestSpeedAllNodesUnreachable(t *testing.T) {
	srv := newTestNode(t, false)
	deadURL := srv.URL
	srv.Close()
	cfg := writeTestConfig(t, deadURL, "")

	code, out, errOut := runCLI("speed", "--config", cfg, "--json", "--download=false", "--duration", "200ms")
	if code != ExitError {
		t.Fatalf("exit code = %d, want %d", code, ExitError)
	}
	if !strings.Contains(out, "所有测速节点均不可达") {
		t.Errorf("JSON 结果应说明节点不可达:\n%s", out)
	}
	if !strings.Contains(errOut, "错误:") {
		t.Errorf("stderr 应输出错误: %q", errOut)
	}
}

func TestSpeedOverallTimeout(t *testing.T) {
	srv := newTestNode(t, true) // 下载端点持续输出
	cfg := writeTestConfig(t, srv.URL, "")

	code, out, errOut := runCLI("speed", "--config", cfg, "--json", "--duration", "5s", "--single=false", "--timeout", "250ms")
	if code != ExitError {
		t.Fatalf("exit code = %d, want %d (stderr=%s)", code, ExitError, errOut)
	}
	if !strings.Contains(errOut, "测速超时") {
		t.Errorf("stderr 应提示超时: %q", errOut)
	}
	var res speed.Result
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("超时后仍应输出有效 JSON: %v\n%s", err, out)
	}
	if !res.Cancelled {
		t.Error("超时结果应标记 cancelled")
	}
}
