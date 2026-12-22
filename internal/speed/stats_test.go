package speed

import (
	"math"
	"testing"
	"time"
)

func TestMbps(t *testing.T) {
	tests := []struct {
		name    string
		bytes   int64
		elapsed time.Duration
		want    float64
	}{
		{"1MB/s = 8Mbps", 1_000_000, time.Second, 8},
		{"12.5MB over 10s = 10Mbps", 12_500_000, 10 * time.Second, 10},
		{"0 字节", 0, time.Second, 0},
		{"0 时长", 1000, 0, 0},
		{"负字节", -10, time.Second, 0},
		{"毫秒级", 1_000_000, 250 * time.Millisecond, 32},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := Mbps(tc.bytes, tc.elapsed); math.Abs(got-tc.want) > 0.01 {
				t.Errorf("Mbps(%d, %s) = %v, want %v", tc.bytes, tc.elapsed, got, tc.want)
			}
		})
	}
}

func TestPercentile(t *testing.T) {
	if got := Percentile(nil, 95); got != 0 {
		t.Errorf("空样本 Percentile = %v, want 0", got)
	}
	samples := []float64{1, 2, 3, 4, 5}
	tests := []struct {
		p    float64
		want float64
	}{
		{0, 1},
		{50, 3},
		{90, 5},
		{95, 5},
		{100, 5},
	}
	for _, tc := range tests {
		if got := Percentile(samples, tc.p); got != tc.want {
			t.Errorf("Percentile(%v, %v) = %v, want %v", samples, tc.p, got, tc.want)
		}
	}

	ten := []float64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}
	if got := Percentile(ten, 90); got != 9 {
		t.Errorf("Percentile(1..10, 90) = %v, want 9", got)
	}
	if got := Percentile(ten, 95); got != 10 {
		t.Errorf("Percentile(1..10, 95) = %v, want 10", got)
	}
	if got := Percentile([]float64{42}, 95); got != 42 {
		t.Errorf("单样本 Percentile = %v, want 42", got)
	}
}

func TestJitter(t *testing.T) {
	if got := Jitter(nil); got != 0 {
		t.Errorf("空样本 Jitter = %v, want 0", got)
	}
	if got := Jitter([]float64{10}); got != 0 {
		t.Errorf("单样本 Jitter = %v, want 0", got)
	}
	got := Jitter([]float64{10, 12, 10, 14})
	want := 8.0 / 3.0
	if math.Abs(got-want) > 1e-9 {
		t.Errorf("Jitter = %v, want %v", got, want)
	}
}

func TestSummarizeRTTs(t *testing.T) {
	minMs, avgMs, p95Ms, jitterMs := SummarizeRTTs([]float64{10, 20, 30, 40, 50})
	if minMs != 10 || avgMs != 30 || p95Ms != 50 || jitterMs != 10 {
		t.Errorf("SummarizeRTTs = (%v, %v, %v, %v), want (10, 30, 50, 10)", minMs, avgMs, p95Ms, jitterMs)
	}

	minMs, avgMs, p95Ms, jitterMs = SummarizeRTTs(nil)
	if minMs != 0 || avgMs != 0 || p95Ms != 0 || jitterMs != 0 {
		t.Errorf("空样本应全为 0，got (%v, %v, %v, %v)", minMs, avgMs, p95Ms, jitterMs)
	}
}

func TestSummarizeRTTsRounding(t *testing.T) {
	minMs, avgMs, p95Ms, jitterMs := SummarizeRTTs([]float64{1.234, 2.345, 3.456})
	if minMs != 1.23 {
		t.Errorf("minMs = %v, want 1.23", minMs)
	}
	if avgMs != 2.35 {
		t.Errorf("avgMs = %v, want 2.35", avgMs)
	}
	if p95Ms != 3.46 {
		t.Errorf("p95Ms = %v, want 3.46", p95Ms)
	}
	if jitterMs != 1.11 {
		t.Errorf("jitterMs = %v, want 1.11", jitterMs)
	}
}
