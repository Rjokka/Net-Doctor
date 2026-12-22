package speed

import (
	"math"
	"sort"
	"time"
)

// Mbps 按 Mbps = bytes × 8 / 秒 / 1e6 计算吞吐（保留两位小数）。
func Mbps(bytes int64, elapsed time.Duration) float64 {
	if bytes <= 0 || elapsed <= 0 {
		return 0
	}
	return roundTo(float64(bytes)*8/elapsed.Seconds()/1e6, 2)
}

// Percentile 返回已排序样本的最近秩百分位数（p 取 0–100）。
func Percentile(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	if p <= 0 {
		return sorted[0]
	}
	if p >= 100 {
		return sorted[len(sorted)-1]
	}
	rank := int(math.Ceil(p / 100 * float64(len(sorted))))
	if rank < 1 {
		rank = 1
	}
	if rank > len(sorted) {
		rank = len(sorted)
	}
	return sorted[rank-1]
}

// Jitter 计算相邻成功样本 RTT 差的平均值；样本不足 2 个时返回 0。
func Jitter(samples []float64) float64 {
	if len(samples) < 2 {
		return 0
	}
	var sum float64
	for i := 1; i < len(samples); i++ {
		sum += math.Abs(samples[i] - samples[i-1])
	}
	return sum / float64(len(samples)-1)
}

// SummarizeRTTs 汇总 RTT 样本（单位毫秒），返回 min、avg、p95 与抖动（均保留两位小数）。
func SummarizeRTTs(samples []float64) (minMs, avgMs, p95Ms, jitterMs float64) {
	if len(samples) == 0 {
		return 0, 0, 0, 0
	}
	sorted := append([]float64(nil), samples...)
	sort.Float64s(sorted)

	var sum float64
	for _, v := range samples {
		sum += v
	}
	minMs = roundTo(sorted[0], 2)
	avgMs = roundTo(sum/float64(len(samples)), 2)
	p95Ms = roundTo(Percentile(sorted, 95), 2)
	jitterMs = roundTo(Jitter(samples), 2)
	return minMs, avgMs, p95Ms, jitterMs
}

// roundTo 将 v 四舍五入到指定小数位。
func roundTo(v float64, decimals int) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	p := math.Pow(10, float64(decimals))
	return math.Round(v*p) / p
}
