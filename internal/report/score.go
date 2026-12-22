package report

import (
	"fmt"
	"math"

	"github.com/Rjokka/Net-Doctor/internal/diagnose"
	"github.com/Rjokka/Net-Doctor/internal/infer"
	"github.com/Rjokka/Net-Doctor/internal/speed"
)

// ComputeSummary 根据诊断、测速与推断结论计算总分、等级与分项得分。
func ComputeSummary(diag *diagnose.Result, spd *speed.Result, findings []infer.Finding) Summary {
	if diag == nil && spd == nil {
		return Summary{
			Score:     0,
			Grade:     "D（较差）",
			Headline:  "数据不足，未能完成体检。",
			SubScores: SubScores{},
		}
	}
	sub := SubScores{
		Connectivity: 100,
		DNS:          100,
		Latency:      100,
		Download:     100,
		Upload:       100,
		Bufferbloat:  100,
	}

	if diag != nil {
		if local := diag.Local; local != nil {
			if local.PrimaryInterface == nil {
				sub.Connectivity -= 70
			}
			if local.GatewayRTT != nil {
				if local.GatewayRTT.Sent > 0 && local.GatewayRTT.Received == 0 {
					sub.Connectivity -= 15
				} else if local.GatewayRTT.LossPct >= 20 {
					sub.Connectivity -= 25
				} else if local.GatewayRTT.LossPct >= 5 {
					sub.Connectivity -= 12
				}
				if local.GatewayRTT.AvgMs > 100 {
					sub.Connectivity -= 10
				}
			}
			if local.WiFi != nil {
				if local.WiFi.SignalDBm <= -85 {
					sub.Connectivity -= 40
				} else if local.WiFi.SignalDBm <= -75 {
					sub.Connectivity -= 25
				} else if local.WiFi.SignalDBm <= -65 {
					sub.Connectivity -= 10
				}
			}
			if local.Wired100M {
				sub.Connectivity -= 20
			}
			if len(local.TUNInterfaces) > 0 {
				sub.Connectivity -= 5
			}
		}
		if dns := diag.DNS; dns != nil {
			sub.DNS -= dns.Failed * 12
			sub.DNS -= dns.Slow * 5
			sub.DNS -= dns.Inconsistent * 3
		}
		if bb := diag.Bufferbloat; bb != nil {
			switch bb.Grade {
			case "good":
				sub.Bufferbloat = 100
			case "moderate":
				sub.Bufferbloat = 65
			case "severe":
				sub.Bufferbloat = 30
			default:
				sub.Bufferbloat = 100
			}
		}
	}

	if spd != nil {
		if lat := spd.Latency; lat != nil {
			for _, target := range lat.Targets {
				if target.Kind == "public" {
					sub.Latency -= int(math.Min(60, target.LossPct*2))
					if target.AvgMs > 150 {
						sub.Latency -= int(math.Min(40, (target.AvgMs-150)/10))
					}
					if target.P95Ms > 300 {
						sub.Latency -= int(math.Min(20, (target.P95Ms-300)/20))
					}
					if target.JitterMs > 50 {
						sub.Latency -= int(math.Min(15, (target.JitterMs-50)/10))
					}
				} else if target.Kind == "gateway" && target.Sent > 0 {
					sub.Latency -= int(math.Min(30, target.LossPct*2))
				}
			}
		}
		if dl := spd.Download; dl != nil {
			sub.Download = downloadScore(dl)
		}
		if up := spd.Upload; up != nil {
			sub.Upload = uploadScore(up.Mbps)
		}
	}

	sub.Connectivity = clampScore(sub.Connectivity)
	sub.DNS = clampScore(sub.DNS)
	sub.Latency = clampScore(sub.Latency)
	sub.Download = clampScore(sub.Download)
	sub.Upload = clampScore(sub.Upload)
	sub.Bufferbloat = clampScore(sub.Bufferbloat)

	weighted := float64(sub.Connectivity)*0.20 +
		float64(sub.DNS)*0.10 +
		float64(sub.Latency)*0.20 +
		float64(sub.Download)*0.20 +
		float64(sub.Upload)*0.10 +
		float64(sub.Bufferbloat)*0.20

	counts := FindingCounts{}
	for _, f := range findings {
		switch f.Severity {
		case "critical":
			counts.Critical++
		case "warn":
			counts.Warn++
		default:
			counts.Info++
		}
	}
	penalty := counts.Critical*8 + counts.Warn*3 + counts.Info*1
	if penalty > 30 {
		penalty = 30
	}
	score := int(math.Round(weighted)) - penalty
	score = clampScore(score)

	grade := "D"
	gradeLabel := "较差"
	switch {
	case score >= 90:
		grade, gradeLabel = "A", "优秀"
	case score >= 75:
		grade, gradeLabel = "B", "良好"
	case score >= 60:
		grade, gradeLabel = "C", "一般"
	}

	headline := "网络整体状态良好，未发现明显瓶颈。"
	switch {
	case counts.Critical > 0:
		headline = fmt.Sprintf("发现 %d 项严重问题，建议优先处理。", counts.Critical)
	case counts.Warn > 0:
		headline = fmt.Sprintf("发现 %d 项需要关注的问题，可参考建议优化。", counts.Warn)
	case counts.Info > 0:
		headline = fmt.Sprintf("发现 %d 项提示信息，网络整体可用。", counts.Info)
	case diag == nil && spd == nil:
		headline = "数据不足，未能完成体检。"
	}

	return Summary{
		Score:     score,
		Grade:     grade + "（" + gradeLabel + "）",
		Headline:  headline,
		SubScores: sub,
		Counts:    counts,
	}
}

func downloadScore(dl *speed.DownloadResult) int {
	score := 100
	if dl.Multi.Bytes == 0 && dl.Multi.Mbps <= 0 {
		return 0
	}
	if dl.Single != nil && dl.Single.Mbps > 0 && dl.Multi.Mbps > 0 {
		ratio := dl.Single.Mbps / dl.Multi.Mbps
		if ratio < 0.5 {
			score -= 15
		} else if ratio < 0.7 {
			score -= 5
		}
	}
	switch {
	case dl.Multi.Mbps < 10:
		score -= 25
	case dl.Multi.Mbps < 25:
		score -= 10
	}
	return score
}

func uploadScore(mbps float64) int {
	score := 100
	switch {
	case mbps <= 0:
		return 0
	case mbps < 5:
		score -= 25
	case mbps < 10:
		score -= 10
	}
	return score
}

func clampScore(v int) int {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}
