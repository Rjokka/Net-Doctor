package speed

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// workerRetryDelay 是工作协程在单次请求失败后的重试间隔。
	workerRetryDelay = 100 * time.Millisecond
	// copyBufferSize 是下载/上传流式复制的缓冲区大小。
	copyBufferSize = 32 * 1024
	// uploadRandomBlockSize 是上传随机数据块的大小。
	uploadRandomBlockSize = 64 * 1024
)

// errTracker 记录并发工作协程中的首个错误与成功响应次数。
type errTracker struct {
	mu        sync.Mutex
	first     error
	count     int
	successes int
}

func (t *errTracker) record(err error) {
	if err == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.count++
	if t.first == nil {
		t.first = err
	}
}

func (t *errTracker) success() {
	t.mu.Lock()
	t.successes++
	t.mu.Unlock()
}

func (t *errTracker) successCount() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.successes
}

func (t *errTracker) err() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.first
}

// downloadOnce 执行一次下载吞吐测量：预热字节丢弃，稳态字节计入结果。
func downloadOnce(
	ctx context.Context,
	client *http.Client,
	urlTemplate string,
	connections int,
	warmup, duration time.Duration,
	chunkBytes int,
	sampleInterval time.Duration,
	userAgent string,
	now func() time.Time,
) (ThroughputResult, error) {
	targetURL := strings.ReplaceAll(urlTemplate, "{bytes}", strconv.Itoa(chunkBytes))
	m := newMeter(warmup, duration, sampleInterval, now)

	phaseCtx, cancel := context.WithTimeout(ctx, warmup+duration)
	defer cancel()

	var wg sync.WaitGroup
	var tracker errTracker
	for i := 0; i < connections; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			downloadWorker(phaseCtx, client, targetURL, m, userAgent, &tracker)
		}()
	}
	wg.Wait()

	res := m.snapshot()
	res.Connections = connections
	if res.Bytes == 0 {
		if err := tracker.err(); err != nil {
			return res, err
		}
		if err := ctx.Err(); err != nil {
			return res, err
		}
		if errors.Is(phaseCtx.Err(), context.DeadlineExceeded) {
			return res, fmt.Errorf("下载测速超时（%s 内未收到任何数据）", warmup+duration)
		}
		return res, errors.New("未测得有效数据：节点返回空响应或数据量为 0")
	}
	return res, nil
}

func downloadWorker(ctx context.Context, client *http.Client, targetURL string, m *meter, userAgent string, tracker *errTracker) {
	buf := make([]byte, copyBufferSize)
	for {
		if ctx.Err() != nil {
			return
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
		if err != nil {
			tracker.record(err)
			return
		}
		if userAgent != "" {
			req.Header.Set("User-Agent", userAgent)
		}
		req.Header.Set("Accept-Encoding", "identity")
		req.Header.Set("Cache-Control", "no-cache")

		resp, err := client.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			tracker.record(err)
			if !sleepContext(ctx, workerRetryDelay) {
				return
			}
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			_, _ = io.CopyN(io.Discard, resp.Body, 1024)
			_ = resp.Body.Close()
			tracker.record(fmt.Errorf("下载节点返回 HTTP %d", resp.StatusCode))
			if !sleepContext(ctx, workerRetryDelay) {
				return
			}
			continue
		}
		tracker.success()

		n, copyErr := io.CopyBuffer(io.Discard, &countingReader{r: resp.Body, add: m.add}, buf)
		_ = resp.Body.Close()
		if copyErr != nil {
			if ctx.Err() != nil {
				return
			}
			tracker.record(copyErr)
			if !sleepContext(ctx, workerRetryDelay) {
				return
			}
			continue
		}
		if n == 0 {
			tracker.record(errors.New("下载节点返回空响应"))
			if !sleepContext(ctx, workerRetryDelay) {
				return
			}
		}
	}
}

// uploadOnce 执行一次上传吞吐测量：流式发送随机数据，预热字节丢弃，稳态字节计入结果。
func uploadOnce(
	ctx context.Context,
	client *http.Client,
	uploadURL string,
	connections int,
	warmup, duration time.Duration,
	chunkBytes int,
	sampleInterval time.Duration,
	userAgent string,
	now func() time.Time,
) (ThroughputResult, error) {
	m := newMeter(warmup, duration, sampleInterval, now)

	phaseCtx, cancel := context.WithTimeout(ctx, warmup+duration)
	defer cancel()

	var wg sync.WaitGroup
	var tracker errTracker
	for i := 0; i < connections; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			uploadWorker(phaseCtx, client, uploadURL, chunkBytes, m, userAgent, &tracker)
		}()
	}
	wg.Wait()

	res := m.snapshot()
	res.Connections = connections
	if res.Bytes == 0 {
		if err := tracker.err(); err != nil {
			return res, err
		}
		if err := ctx.Err(); err != nil {
			return res, err
		}
		if errors.Is(phaseCtx.Err(), context.DeadlineExceeded) {
			return res, fmt.Errorf("上传测速超时（%s 内未测得任何数据）", warmup+duration)
		}
		return res, errors.New("未测得有效数据：上传节点未接收数据")
	}
	// 上传即使发送了字节，如果没有任何一次成功响应，也视为失败（不能用失败请求的字节占位）。
	if tracker.successCount() == 0 {
		if err := tracker.err(); err != nil {
			return res, err
		}
		if ctx.Err() != nil {
			return res, nil
		}
	}
	return res, nil
}

func uploadWorker(ctx context.Context, client *http.Client, uploadURL string, chunkBytes int, m *meter, userAgent string, tracker *errTracker) {
	for {
		if ctx.Err() != nil {
			return
		}
		body, err := newRandomReader(int64(chunkBytes), uploadRandomBlockSize)
		if err != nil {
			tracker.record(err)
			return
		}
		cr := &countingReader{r: body, add: m.add}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, uploadURL, cr)
		if err != nil {
			tracker.record(err)
			return
		}
		req.ContentLength = int64(chunkBytes)
		req.Header.Set("Content-Type", "application/octet-stream")
		req.Header.Set("Accept-Encoding", "identity")
		if userAgent != "" {
			req.Header.Set("User-Agent", userAgent)
		}

		resp, err := client.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			tracker.record(err)
			if !sleepContext(ctx, workerRetryDelay) {
				return
			}
			continue
		}
		_, _ = io.CopyN(io.Discard, resp.Body, 1024)
		_ = resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			tracker.record(fmt.Errorf("上传节点返回 HTTP %d", resp.StatusCode))
			if !sleepContext(ctx, workerRetryDelay) {
				return
			}
			continue
		}
		tracker.success()
	}
}

// randomReader 以固定随机块循环填充，流式产生 total 字节随机数据，不整块占用内存。
type randomReader struct {
	remaining int64
	block     []byte
	off       int
}

func newRandomReader(total int64, blockSize int) (*randomReader, error) {
	if total <= 0 {
		return nil, errors.New("上传数据块大小必须大于 0")
	}
	if blockSize <= 0 {
		blockSize = copyBufferSize
	}
	if int64(blockSize) > total {
		blockSize = int(total)
	}
	block := make([]byte, blockSize)
	if _, err := rand.Read(block); err != nil {
		return nil, fmt.Errorf("生成上传随机数据失败: %w", err)
	}
	return &randomReader{remaining: total, block: block}, nil
}

func (r *randomReader) Read(p []byte) (int, error) {
	if r.remaining <= 0 {
		return 0, io.EOF
	}
	if len(p) == 0 {
		return 0, nil
	}
	written := 0
	for written < len(p) && r.remaining > 0 {
		n := copy(p[written:], r.block[r.off:])
		r.off += n
		if r.off >= len(r.block) {
			r.off = 0
		}
		written += n
		r.remaining -= int64(n)
	}
	return written, nil
}
