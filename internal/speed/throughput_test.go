package speed

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 0
	}
	return len(p), nil
}

func TestDownloadOnceMultiAndSamples(t *testing.T) {
	var requests atomic.Int32
	var wrongBytes atomic.Int32
	const chunk = 64 * 1024
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Query().Get("bytes") != strconv.Itoa(chunk) {
			wrongBytes.Add(1)
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = io.CopyN(w, zeroReader{}, chunk)
	}))
	defer srv.Close()

	start := time.Now()
	res, err := downloadOnce(
		context.Background(), srv.Client(),
		srv.URL+"/down?bytes={bytes}",
		2,
		80*time.Millisecond, 300*time.Millisecond,
		chunk, 50*time.Millisecond,
		"NetDoctor/test", nil,
	)
	if err != nil {
		t.Fatalf("downloadOnce() error = %v", err)
	}
	elapsed := time.Since(start)
	if elapsed < 300*time.Millisecond || elapsed > 2*time.Second {
		t.Errorf("耗时 %s 不在合理范围（约 380ms）", elapsed)
	}
	if res.Connections != 2 {
		t.Errorf("Connections = %d, want 2", res.Connections)
	}
	if res.Bytes <= 0 || res.Mbps <= 0 {
		t.Errorf("应测得有效吞吐: %+v", res)
	}
	if res.ElapsedSeconds <= 0 || res.ElapsedSeconds > 0.3 {
		t.Errorf("ElapsedSeconds = %v, want (0, 0.3]", res.ElapsedSeconds)
	}
	if len(res.Samples) == 0 {
		t.Fatal("Samples 不应为空")
	}
	if len(res.Samples) > 6 {
		t.Errorf("采样点数量 %d 超出预期（300ms / 50ms = 6）", len(res.Samples))
	}
	for _, s := range res.Samples {
		if s.TMs <= 0 || s.TMs > 300 {
			t.Errorf("采样点时间越界: %+v", s)
		}
		if s.Mbps < 0 {
			t.Errorf("采样点速率不能为负: %+v", s)
		}
	}
	if res.PeakMbps <= 0 {
		t.Errorf("PeakMbps = %v, want > 0", res.PeakMbps)
	}
	if requests.Load() == 0 {
		t.Error("服务端未收到下载请求")
	}
	if wrongBytes.Load() != 0 {
		t.Errorf("{bytes} 模板替换错误，出现 %d 次", wrongBytes.Load())
	}
}

func TestDownloadOnceWithoutTemplate(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		_, _ = io.CopyN(w, zeroReader{}, 32*1024)
	}))
	defer srv.Close()

	res, err := downloadOnce(
		context.Background(), srv.Client(),
		srv.URL+"/fixed",
		1,
		30*time.Millisecond, 150*time.Millisecond,
		32*1024, 50*time.Millisecond,
		"", nil,
	)
	if err != nil {
		t.Fatalf("downloadOnce() error = %v", err)
	}
	if res.Bytes <= 0 || requests.Load() == 0 {
		t.Errorf("未测得数据: %+v, requests=%d", res, requests.Load())
	}
}

func TestDownloadOnceHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()

	res, err := downloadOnce(
		context.Background(), srv.Client(),
		srv.URL+"/down",
		1,
		20*time.Millisecond, 100*time.Millisecond,
		32*1024, 50*time.Millisecond,
		"", nil,
	)
	if err == nil {
		t.Fatal("HTTP 500 应返回错误")
	}
	if !strings.Contains(err.Error(), "HTTP 500") {
		t.Errorf("错误信息应包含 HTTP 500，got %v", err)
	}
	if res.Bytes != 0 {
		t.Errorf("失败时不应有字节计数，got %d", res.Bytes)
	}
}

func TestDownloadOnceEmptyResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	_, err := downloadOnce(
		context.Background(), srv.Client(),
		srv.URL+"/empty",
		1,
		20*time.Millisecond, 100*time.Millisecond,
		32*1024, 50*time.Millisecond,
		"", nil,
	)
	if err == nil {
		t.Fatal("空响应应返回错误，不能以 0 占位")
	}
}

func TestDownloadOncePhaseTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done() // 接受连接但永不返回响应头
	}))
	defer srv.Close()

	res, err := downloadOnce(
		context.Background(), srv.Client(),
		srv.URL+"/hang",
		1,
		30*time.Millisecond, 80*time.Millisecond,
		32*1024, 50*time.Millisecond,
		"", nil,
	)
	if err == nil {
		t.Fatal("阶段超时且无数据应返回错误")
	}
	if !strings.Contains(err.Error(), "超时") {
		t.Errorf("错误信息应说明超时而非空响应，got %v", err)
	}
	if res.Bytes != 0 {
		t.Errorf("不应有字节计数，got %d", res.Bytes)
	}
}

func TestDownloadOnceUnreachable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	url := srv.URL
	srv.Close()

	_, err := downloadOnce(
		context.Background(), http.DefaultClient,
		url+"/down",
		1,
		20*time.Millisecond, 100*time.Millisecond,
		32*1024, 50*time.Millisecond,
		"", nil,
	)
	if err == nil {
		t.Fatal("节点不可达应返回错误")
	}
}

func TestDownloadOnceCancellation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(150 * time.Millisecond)
		cancel()
	}()

	start := time.Now()
	res, err := downloadOnce(
		ctx, srv.Client(),
		srv.URL+"/down",
		2,
		30*time.Millisecond, 5*time.Second,
		64*1024, 50*time.Millisecond,
		"", nil,
	)
	elapsed := time.Since(start)
	if elapsed > 2*time.Second {
		t.Errorf("取消后应立即结束，耗时 %s", elapsed)
	}
	if err != nil {
		t.Fatalf("取消时已有数据应返回部分结果，err = %v", err)
	}
	if res.Bytes <= 0 {
		t.Error("取消前应已测得部分数据")
	}
	if res.ElapsedSeconds > 1 {
		t.Errorf("取消后 ElapsedSeconds 应远小于 5s，got %v", res.ElapsedSeconds)
	}
}

func TestUploadOnceStreaming(t *testing.T) {
	var requests atomic.Int32
	var receivedBytes atomic.Int64
	var wrongLength atomic.Int32
	var wrongType atomic.Int32
	var sawNonZero atomic.Bool
	const chunk = 64 * 1024
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		requests.Add(1)
		if r.ContentLength != chunk {
			wrongLength.Add(1)
		}
		if r.Header.Get("Content-Type") != "application/octet-stream" {
			wrongType.Add(1)
		}
		buf := make([]byte, 32*1024)
		first := true
		for {
			n, err := r.Body.Read(buf)
			if n > 0 {
				receivedBytes.Add(int64(n))
				if first {
					for _, b := range buf[:n] {
						if b != 0 {
							sawNonZero.Store(true)
							break
						}
					}
					first = false
				}
			}
			if err != nil {
				break
			}
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	start := time.Now()
	res, err := uploadOnce(
		context.Background(), srv.Client(),
		srv.URL+"/up",
		2,
		80*time.Millisecond, 300*time.Millisecond,
		chunk, 50*time.Millisecond,
		"NetDoctor/test", nil,
	)
	if err != nil {
		t.Fatalf("uploadOnce() error = %v", err)
	}
	if elapsed := time.Since(start); elapsed < 300*time.Millisecond || elapsed > 2*time.Second {
		t.Errorf("耗时 %s 不在合理范围（约 380ms）", elapsed)
	}
	if res.Connections != 2 {
		t.Errorf("Connections = %d, want 2", res.Connections)
	}
	if res.Bytes <= 0 || res.Mbps <= 0 {
		t.Errorf("应测得有效上传吞吐: %+v", res)
	}
	if len(res.Samples) == 0 {
		t.Error("Samples 不应为空")
	}
	if requests.Load() == 0 || receivedBytes.Load() == 0 {
		t.Error("服务端未收到上传数据")
	}
	if wrongLength.Load() != 0 {
		t.Errorf("Content-Length 应为 %d，出现 %d 次异常", chunk, wrongLength.Load())
	}
	if wrongType.Load() != 0 {
		t.Errorf("Content-Type 应为 application/octet-stream，出现 %d 次异常", wrongType.Load())
	}
	if !sawNonZero.Load() {
		t.Error("上传数据应包含随机非零字节")
	}
}

func TestUploadOnceHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		http.Error(w, "rejected", http.StatusInternalServerError)
	}))
	defer srv.Close()

	res, err := uploadOnce(
		context.Background(), srv.Client(),
		srv.URL+"/up",
		1,
		20*time.Millisecond, 100*time.Millisecond,
		32*1024, 50*time.Millisecond,
		"", nil,
	)
	if err == nil {
		t.Fatal("HTTP 500 应返回错误")
	}
	if !strings.Contains(err.Error(), "HTTP 500") {
		t.Errorf("错误信息应包含 HTTP 500，got %v", err)
	}
	_ = res // 失败请求即使发送了字节也不应作为有效结果，runner 会丢弃该结果
}

func TestUploadOncePhaseTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		<-r.Context().Done() // 读完请求体但不返回响应
	}))
	defer srv.Close()

	_, err := uploadOnce(
		context.Background(), srv.Client(),
		srv.URL+"/hang",
		1,
		80*time.Millisecond, 80*time.Millisecond,
		1024, 50*time.Millisecond,
		"", nil,
	)
	if err == nil {
		t.Fatal("阶段超时且无稳态数据应返回错误")
	}
	if !strings.Contains(err.Error(), "超时") {
		t.Errorf("错误信息应说明超时而非未接收数据，got %v", err)
	}
}

func TestUploadOnceCancellation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 慢慢读取请求体，确保取消时仍在传输中。
		buf := make([]byte, 1024)
		for {
			if _, err := r.Body.Read(buf); err != nil {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(200 * time.Millisecond)
		cancel()
	}()

	start := time.Now()
	res, err := uploadOnce(
		ctx, srv.Client(),
		srv.URL+"/up",
		1,
		30*time.Millisecond, 5*time.Second,
		256*1024, 50*time.Millisecond,
		"", nil,
	)
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("取消后应立即结束，耗时 %s", elapsed)
	}
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("取消时错误应为 context.Canceled，got %v", err)
		}
		return
	}
	if res.Bytes <= 0 {
		t.Error("取消前应已测得部分上传数据")
	}
	if res.ElapsedSeconds > 1 {
		t.Errorf("取消后 ElapsedSeconds 应远小于 5s，got %v", res.ElapsedSeconds)
	}
}

func TestRandomReader(t *testing.T) {
	if _, err := newRandomReader(0, 1024); err == nil {
		t.Error("total <= 0 应返回错误")
	}

	const total = 200_000
	rr, err := newRandomReader(total, 4096)
	if err != nil {
		t.Fatal(err)
	}
	if len(rr.block) != 4096 {
		t.Errorf("随机块大小 = %d, want 4096（不应整块分配 total）", len(rr.block))
	}

	buf := make([]byte, 1000)
	var read int64
	nonZero := false
	for {
		n, err := rr.Read(buf)
		if n > 0 {
			read += int64(n)
			if read > total {
				t.Fatalf("读取字节数超过 total: %d > %d", read, total)
			}
			if !nonZero {
				for _, b := range buf[:n] {
					if b != 0 {
						nonZero = true
						break
					}
				}
			}
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("Read() error = %v", err)
		}
	}
	if read != total {
		t.Errorf("总读取字节 = %d, want %d", read, total)
	}
	if !nonZero {
		t.Error("随机数据不应全为 0")
	}
	// EOF 之后继续读取仍应返回 EOF。
	if n, err := rr.Read(buf); n != 0 || !errors.Is(err, io.EOF) {
		t.Errorf("EOF 后 Read = (%d, %v), want (0, EOF)", n, err)
	}
}

func TestCountingReader(t *testing.T) {
	var total int
	cr := &countingReader{
		r: strings.NewReader("hello world"),
		add: func(n int) {
			total += n
		},
	}
	data, err := io.ReadAll(cr)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "hello world" {
		t.Errorf("data = %q", data)
	}
	if total != len("hello world") {
		t.Errorf("计数 = %d, want %d", total, len("hello world"))
	}
}
