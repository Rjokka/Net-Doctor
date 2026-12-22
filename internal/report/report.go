// Package report 负责体检报告的数据模型、评分、脱敏与多格式导出。
package report

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"runtime"
	"time"

	"github.com/Rjokka/Net-Doctor/internal/diagnose"
	"github.com/Rjokka/Net-Doctor/internal/infer"
	"github.com/Rjokka/Net-Doctor/internal/speed"
	"github.com/Rjokka/Net-Doctor/internal/version"
)

// SchemaVersion 是报告 JSON 的结构版本。
const SchemaVersion = 1

// FindingCounts 是各严重程度结论数量。
type FindingCounts struct {
	Critical int `json:"critical"`
	Warn     int `json:"warn"`
	Info     int `json:"info"`
}

// SubScores 是分项得分（0–100）。
type SubScores struct {
	Connectivity int `json:"connectivity"`
	DNS          int `json:"dns"`
	Latency      int `json:"latency"`
	Download     int `json:"download"`
	Upload       int `json:"upload"`
	Bufferbloat  int `json:"bufferbloat"`
}

// Summary 是报告总览。
type Summary struct {
	Score     int           `json:"score"`
	Grade     string        `json:"grade"`
	Headline  string        `json:"headline"`
	SubScores SubScores     `json:"sub_scores"`
	Counts    FindingCounts `json:"finding_counts"`
}

// Environment 是报告生成环境信息。
type Environment struct {
	OS          string `json:"os"`
	Arch        string `json:"arch"`
	Hostname    string `json:"hostname,omitempty"`
	ToolVersion string `json:"tool_version"`
}

// Report 是一次完整体检的报告。
type Report struct {
	SchemaVersion int              `json:"schema_version"`
	ID            string           `json:"id"`
	ToolVersion   string           `json:"tool_version"`
	GeneratedAt   time.Time        `json:"generated_at"`
	StartedAt     time.Time        `json:"started_at"`
	FinishedAt    time.Time        `json:"finished_at"`
	DurationMs    int64            `json:"duration_ms"`
	Summary       Summary          `json:"summary"`
	Diagnosis     *diagnose.Result `json:"diagnosis,omitempty"`
	Speed         *speed.Result    `json:"speed,omitempty"`
	Findings      []infer.Finding  `json:"findings"`
	Warnings      []string         `json:"warnings,omitempty"`
	Failures      []string         `json:"failures,omitempty"`
	Cancelled     bool             `json:"cancelled,omitempty"`
	Masked        bool             `json:"masked"`
	Environment   Environment      `json:"environment"`
}

// BuildInput 是构建报告的输入。
type BuildInput struct {
	ID          string
	Diagnosis   *diagnose.Result
	Speed       *speed.Result
	Findings    []infer.Finding
	Warnings    []string
	Failures    []string
	Cancelled   bool
	StartedAt   time.Time
	FinishedAt  time.Time
	ToolVersion string
}

// Build 构建报告并计算评分与环境信息。
func Build(in BuildInput) *Report {
	now := time.Now()
	started := in.StartedAt
	if started.IsZero() {
		if in.Diagnosis != nil {
			started = in.Diagnosis.StartedAt
		} else if in.Speed != nil {
			started = in.Speed.StartedAt
		} else {
			started = now
		}
	}
	finished := in.FinishedAt
	if finished.IsZero() {
		if in.Diagnosis != nil && !in.Diagnosis.FinishedAt.IsZero() {
			finished = in.Diagnosis.FinishedAt
		} else if in.Speed != nil && !in.Speed.FinishedAt.IsZero() {
			finished = in.Speed.FinishedAt
		} else {
			finished = now
		}
	}
	if finished.Before(started) {
		finished = started
	}
	toolVersion := in.ToolVersion
	if toolVersion == "" {
		toolVersion = version.Version
	}
	id := in.ID
	if id == "" {
		id = NewID(started)
	}
	findings := in.Findings
	if findings == nil {
		findings = []infer.Finding{}
	}
	hostname, _ := os.Hostname()
	summary := ComputeSummary(in.Diagnosis, in.Speed, findings)
	r := &Report{
		SchemaVersion: SchemaVersion,
		ID:            id,
		ToolVersion:   toolVersion,
		GeneratedAt:   now,
		StartedAt:     started,
		FinishedAt:    finished,
		DurationMs:    finished.Sub(started).Milliseconds(),
		Summary:       summary,
		Diagnosis:     in.Diagnosis,
		Speed:         in.Speed,
		Findings:      findings,
		Warnings:      in.Warnings,
		Failures:      in.Failures,
		Cancelled:     in.Cancelled,
		Masked:        false,
		Environment: Environment{
			OS:          runtime.GOOS,
			Arch:        runtime.GOARCH,
			Hostname:    hostname,
			ToolVersion: toolVersion,
		},
	}
	return r
}

// NewID 生成基于时间与随机后缀的报告 ID。
func NewID(t time.Time) string {
	var buf [3]byte
	_, _ = rand.Read(buf[:])
	return t.Local().Format("20060102-150405") + "-" + hex.EncodeToString(buf[:])
}
