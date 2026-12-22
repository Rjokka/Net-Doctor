package speed

import (
	"sync"
	"testing"
	"time"
)

type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func newFakeClock() *fakeClock {
	return &fakeClock{t: time.Unix(1_000_000, 0)}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

func TestMeterWarmupAndBuckets(t *testing.T) {
	clk := newFakeClock()
	m := newMeter(time.Second, 2*time.Second, 500*time.Millisecond, clk.Now)

	m.add(5_000_000) // t=0，预热窗口内，丢弃
	clk.Advance(time.Second)
	m.add(1_000_000) // steady=0 -> bucket 0
	clk.Advance(250 * time.Millisecond)
	m.add(1_000_000) // steady=0.25s -> bucket 0
	clk.Advance(250 * time.Millisecond)
	m.add(1_500_000) // steady=0.5s -> bucket 1
	clk.Advance(500 * time.Millisecond)
	m.add(500_000) // steady=1.0s -> bucket 2
	clk.Advance(500 * time.Millisecond)
	m.add(2_000_000)                    // steady=1.5s -> bucket 3
	clk.Advance(500 * time.Millisecond) // steady=2.0s

	res := m.snapshot()
	if res.WarmupBytes != 5_000_000 {
		t.Errorf("WarmupBytes = %d, want 5000000", res.WarmupBytes)
	}
	if res.Bytes != 6_000_000 {
		t.Errorf("Bytes = %d, want 6000000", res.Bytes)
	}
	if res.ElapsedSeconds != 2 {
		t.Errorf("ElapsedSeconds = %v, want 2", res.ElapsedSeconds)
	}
	if res.Mbps != 24 {
		t.Errorf("Mbps = %v, want 24", res.Mbps)
	}
	if res.PeakMbps != 32 {
		t.Errorf("PeakMbps = %v, want 32", res.PeakMbps)
	}
	if len(res.Samples) != 4 {
		t.Fatalf("len(Samples) = %d, want 4: %+v", len(res.Samples), res.Samples)
	}
	wantT := []int64{500, 1000, 1500, 2000}
	wantMbps := []float64{32, 24, 8, 32}
	for i := range wantT {
		if res.Samples[i].TMs != wantT[i] || res.Samples[i].Mbps != wantMbps[i] {
			t.Errorf("sample[%d] = %+v, want t=%d mbps=%v", i, res.Samples[i], wantT[i], wantMbps[i])
		}
	}

	// 超出稳态窗口的字节应被忽略。
	clk.Advance(time.Second)
	m.add(9_000_000)
	res2 := m.snapshot()
	if res2.Bytes != 6_000_000 {
		t.Errorf("超出窗口的字节不应计入，Bytes = %d", res2.Bytes)
	}
}

func TestMeterPartialSnapshot(t *testing.T) {
	clk := newFakeClock()
	m := newMeter(0, 2*time.Second, 500*time.Millisecond, clk.Now)
	clk.Advance(100 * time.Millisecond)
	m.add(1_000_000)
	clk.Advance(200 * time.Millisecond) // elapsed=0.3s

	res := m.snapshot()
	if res.ElapsedSeconds != 0.3 {
		t.Errorf("ElapsedSeconds = %v, want 0.3", res.ElapsedSeconds)
	}
	if res.Mbps != 26.67 {
		t.Errorf("Mbps = %v, want 26.67", res.Mbps)
	}
	if res.PeakMbps != 26.67 {
		t.Errorf("PeakMbps = %v, want 26.67", res.PeakMbps)
	}
	if len(res.Samples) != 1 || res.Samples[0].TMs != 300 || res.Samples[0].Mbps != 26.67 {
		t.Errorf("Samples = %+v, want [{TMs:300 Mbps:26.67}]", res.Samples)
	}
}

func TestMeterZeroElapsed(t *testing.T) {
	clk := newFakeClock()
	m := newMeter(time.Second, 2*time.Second, 500*time.Millisecond, clk.Now)
	res := m.snapshot()
	if res.Mbps != 0 || res.PeakMbps != 0 || len(res.Samples) != 0 || res.ElapsedSeconds != 0 {
		t.Errorf("未开始时 snapshot 应为空: %+v", res)
	}
}

func TestMeterBeforeWarmupEndsSnapshot(t *testing.T) {
	clk := newFakeClock()
	m := newMeter(2*time.Second, 3*time.Second, 500*time.Millisecond, clk.Now)
	m.add(1234)
	clk.Advance(time.Second)
	res := m.snapshot()
	if res.Bytes != 0 || res.Mbps != 0 || res.ElapsedSeconds != 0 {
		t.Errorf("预热期内不应有稳态数据: %+v", res)
	}
	if res.WarmupBytes != 1234 {
		t.Errorf("WarmupBytes = %d, want 1234", res.WarmupBytes)
	}
}

func TestMeterConcurrentAdd(t *testing.T) {
	clk := newFakeClock()
	m := newMeter(0, 10*time.Second, time.Second, clk.Now)
	clk.Advance(time.Millisecond) // 避免 t=0 边界

	const goroutines = 8
	const perGoroutine = 1000
	var wg sync.WaitGroup
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < perGoroutine; j++ {
				m.add(100)
			}
		}()
	}
	wg.Wait()

	res := m.snapshot()
	want := int64(goroutines * perGoroutine * 100)
	if res.Bytes != want {
		t.Errorf("并发累加 Bytes = %d, want %d", res.Bytes, want)
	}
}
