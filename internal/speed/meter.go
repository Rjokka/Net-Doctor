package speed

import (
	"io"
	"math"
	"sync"
	"time"
)

// meter 基于单调时钟统计预热与稳态窗口内的字节数，并按采样间隔分桶。
// 预热窗口内的字节会被丢弃（仅记录在 WarmupBytes 中）。
type meter struct {
	mu       sync.Mutex
	start    time.Time
	warmup   time.Duration
	duration time.Duration
	bucket   time.Duration
	now      func() time.Time

	measured    int64
	warmupBytes int64
	buckets     []int64
}

func newMeter(warmup, duration, bucket time.Duration, now func() time.Time) *meter {
	if now == nil {
		now = time.Now
	}
	if bucket <= 0 {
		bucket = 250 * time.Millisecond
	}
	n := int(math.Ceil(duration.Seconds() / bucket.Seconds()))
	if n < 1 {
		n = 1
	}
	return &meter{
		start:    now(),
		warmup:   warmup,
		duration: duration,
		bucket:   bucket,
		now:      now,
		buckets:  make([]int64, n),
	}
}

// add 记录在“当前时刻”完成的 n 个字节。
func (m *meter) add(n int) {
	if n <= 0 {
		return
	}
	elapsed := m.now().Sub(m.start)
	if elapsed < 0 {
		elapsed = 0
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if elapsed < m.warmup {
		m.warmupBytes += int64(n)
		return
	}
	steady := elapsed - m.warmup
	if steady > m.duration {
		return // 超出稳态窗口的字节忽略
	}
	m.measured += int64(n)
	idx := int(steady / m.bucket)
	if idx >= len(m.buckets) {
		idx = len(m.buckets) - 1
	}
	if idx < 0 {
		idx = 0
	}
	m.buckets[idx] += int64(n)
}

// snapshot 生成当前吞吐结果（不含 Connections 字段，由调用方填充）。
func (m *meter) snapshot() ThroughputResult {
	m.mu.Lock()
	defer m.mu.Unlock()

	elapsed := m.now().Sub(m.start) - m.warmup
	if elapsed < 0 {
		elapsed = 0
	}
	if elapsed > m.duration {
		elapsed = m.duration
	}
	elapsedSec := elapsed.Seconds()

	res := ThroughputResult{
		Bytes:          m.measured,
		WarmupBytes:    m.warmupBytes,
		ElapsedSeconds: roundTo(elapsedSec, 3),
	}
	if elapsedSec > 0 {
		res.Mbps = roundTo(float64(m.measured)*8/elapsedSec/1e6, 2)
	}

	var peak float64
	samples := make([]Sample, 0, len(m.buckets))
	for i, b := range m.buckets {
		start := time.Duration(i) * m.bucket
		if start >= elapsed {
			break
		}
		dur := m.bucket
		if start+dur > elapsed {
			dur = elapsed - start
		}
		if dur <= 0 {
			continue
		}
		mbps := float64(b) * 8 / dur.Seconds() / 1e6
		if mbps > peak {
			peak = mbps
		}
		samples = append(samples, Sample{
			TMs:  (start + dur).Milliseconds(),
			Mbps: roundTo(mbps, 2),
		})
	}
	res.Samples = samples
	res.PeakMbps = roundTo(peak, 2)
	return res
}

// countingReader 在读取时回调已读字节数。
type countingReader struct {
	r   io.Reader
	add func(int)
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if n > 0 && c.add != nil {
		c.add(n)
	}
	return n, err
}
