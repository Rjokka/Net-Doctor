// Package infer 实现 NetDoctor 的瓶颈推断规则引擎。
package infer

import (
	"github.com/Rjokka/Net-Doctor/internal/diagnose"
	"github.com/Rjokka/Net-Doctor/internal/speed"
)

// Evidence 是一条可读的原始证据（包含数字与单位）。
type Evidence struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// Suggestion 是可执行的改进建议。
type Suggestion struct {
	Steps    []string `json:"steps"`
	Risk     string   `json:"risk"` // low | medium | high
	Commands []string `json:"commands,omitempty"`
}

// Finding 是一条推断结论。
type Finding struct {
	ID         string         `json:"id"`
	RuleID     string         `json:"rule_id"`
	Category   string         `json:"category"`
	Hypothesis string         `json:"hypothesis"`
	Severity   string         `json:"severity"`   // info | warn | critical
	Confidence string         `json:"confidence"` // high | medium | low
	Evidence   []Evidence     `json:"evidence"`
	Metrics    map[string]any `json:"metrics,omitempty"`
	Suggestion Suggestion     `json:"suggestion"`
}

// Thresholds 是规则阈值（来自配置，默认值与 config 默认值一致）。
type Thresholds struct {
	WiFiWeakDBm            int
	WiFiFairDBm            int
	WiredSlowMbps          int
	BufferbloatModerateMs  float64
	BufferbloatSevereMs    float64
	LossWarnPct            float64
	LossCriticalPct        float64
	GatewayLatencyHighMs   float64
	PublicLatencyHighMs    float64
	PublicP95HighMs        float64
	ConnectionsWarn        int
	ConnectionsCritical    int
	SingleToMultiRatioWarn float64
	WiredMeasuredMinMbps   float64
	WiredMeasuredMaxMbps   float64
}

// DefaultThresholds 返回默认阈值。
func DefaultThresholds() Thresholds {
	return Thresholds{
		WiFiWeakDBm:            -75,
		WiFiFairDBm:            -65,
		WiredSlowMbps:          100,
		BufferbloatModerateMs:  30,
		BufferbloatSevereMs:    100,
		LossWarnPct:            5,
		LossCriticalPct:        20,
		GatewayLatencyHighMs:   50,
		PublicLatencyHighMs:    150,
		PublicP95HighMs:        300,
		ConnectionsWarn:        500,
		ConnectionsCritical:    1500,
		SingleToMultiRatioWarn: 0.5,
		WiredMeasuredMinMbps:   80,
		WiredMeasuredMaxMbps:   115,
	}
}

func (t Thresholds) withDefaults() Thresholds {
	d := DefaultThresholds()
	if t.WiFiWeakDBm == 0 {
		t.WiFiWeakDBm = d.WiFiWeakDBm
	}
	if t.WiFiFairDBm == 0 {
		t.WiFiFairDBm = d.WiFiFairDBm
	}
	if t.WiredSlowMbps <= 0 {
		t.WiredSlowMbps = d.WiredSlowMbps
	}
	if t.BufferbloatModerateMs <= 0 {
		t.BufferbloatModerateMs = d.BufferbloatModerateMs
	}
	if t.BufferbloatSevereMs <= 0 {
		t.BufferbloatSevereMs = d.BufferbloatSevereMs
	}
	if t.LossWarnPct <= 0 {
		t.LossWarnPct = d.LossWarnPct
	}
	if t.LossCriticalPct <= 0 {
		t.LossCriticalPct = d.LossCriticalPct
	}
	if t.GatewayLatencyHighMs <= 0 {
		t.GatewayLatencyHighMs = d.GatewayLatencyHighMs
	}
	if t.PublicLatencyHighMs <= 0 {
		t.PublicLatencyHighMs = d.PublicLatencyHighMs
	}
	if t.PublicP95HighMs <= 0 {
		t.PublicP95HighMs = d.PublicP95HighMs
	}
	if t.ConnectionsWarn <= 0 {
		t.ConnectionsWarn = d.ConnectionsWarn
	}
	if t.ConnectionsCritical <= 0 {
		t.ConnectionsCritical = d.ConnectionsCritical
	}
	if t.SingleToMultiRatioWarn <= 0 {
		t.SingleToMultiRatioWarn = d.SingleToMultiRatioWarn
	}
	if t.WiredMeasuredMinMbps <= 0 {
		t.WiredMeasuredMinMbps = d.WiredMeasuredMinMbps
	}
	if t.WiredMeasuredMaxMbps <= 0 {
		t.WiredMeasuredMaxMbps = d.WiredMeasuredMaxMbps
	}
	return t
}

// Input 是推断引擎输入（诊断结果 + 测速结果）。
type Input struct {
	Diagnosis  *diagnose.Result
	Speed      *speed.Result
	Thresholds Thresholds
}
