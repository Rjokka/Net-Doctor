// Package check 编排一键体检：诊断 + 测速 + Bufferbloat + 推断 + 报告。
package check

import (
	"context"
	"fmt"
	"time"

	"github.com/Rjokka/Net-Doctor/internal/diagnose"
	"github.com/Rjokka/Net-Doctor/internal/infer"
	"github.com/Rjokka/Net-Doctor/internal/report"
	"github.com/Rjokka/Net-Doctor/internal/speed"
	"github.com/Rjokka/Net-Doctor/internal/version"
)

// ProgressEvent 是一键体检的进度事件。
type ProgressEvent struct {
	Stage   string `json:"stage"`  // connectivity | dns | proxy | latency | download | upload | bufferbloat | infer | done
	Status  string `json:"status"` // start | info | done | failed | cancelled
	Message string `json:"message"`
}

// Options 是一键体检输入参数。
type Options struct {
	Diagnose    diagnose.Options
	Speed       speed.Options
	Thresholds  infer.Thresholds
	ToolVersion string
	Progress    func(ProgressEvent)
}

func (o Options) emit(stage, status, message string) {
	if o.Progress != nil {
		o.Progress(ProgressEvent{Stage: stage, Status: status, Message: message})
	}
}

// Run 执行一次完整体检并返回报告。ctx 取消时返回已生成的报告与 ctx.Err()。
func Run(ctx context.Context, opts Options) (*report.Report, error) {
	start := time.Now()
	toolVersion := opts.ToolVersion
	if toolVersion == "" {
		toolVersion = version.Version
	}

	// 1) 诊断（不含 Bufferbloat，放在测速之后）
	diagOpts := opts.Diagnose
	diagOpts.IncludeBufferbloat = false
	diagOpts.Progress = func(ev diagnose.Progress) {
		opts.emit(ev.Stage, ev.Status, ev.Message)
	}
	diagRes := diagnose.Run(ctx, diagOpts)

	// 2) 测速（延迟 → 下载 → 上传）
	speedOpts := opts.Speed
	if speedOpts.ToolVersion == "" {
		speedOpts.ToolVersion = toolVersion
	}
	if speedOpts.UserAgent == "" {
		speedOpts.UserAgent = version.UserAgent()
	}
	speedOpts.Progress = func(ev speed.ProgressEvent) {
		stage := ev.Phase
		switch ev.Phase {
		case "init", "done":
			return
		case "node":
			stage = "latency"
		}
		opts.emit(stage, ev.Status, ev.Message)
	}
	speedRes, speedErr := speed.Run(ctx, speedOpts)
	warnings := append([]string(nil), diagRes.Warnings...)
	failures := []string{}
	if speedRes != nil {
		warnings = append(warnings, speedRes.Warnings...)
		failures = append(failures, speedRes.Failures...)
	}
	if speedErr != nil && ctx.Err() == nil {
		failures = append(failures, "测速失败: "+speedErr.Error())
	}

	// 3) Bufferbloat（放在上传之后）
	if ctx.Err() == nil {
		opts.emit("bufferbloat", "start", "测量空闲与下载满载延迟增量 ...")
		nodeAvailable := speedRes != nil && speedRes.Node.Name != ""
		skipReason := ""
		if !opts.Speed.Download {
			skipReason = "未启用下载测速，跳过 Bufferbloat 测量"
		} else if !nodeAvailable {
			skipReason = "未选中可用测速节点，跳过 Bufferbloat 测量"
		}
		if skipReason == "" {
			bbOpts := diagOpts
			bbOpts.Nodes = []speed.Node{speedRes.Node}
			bb, bbCheck := diagnose.MeasureBufferbloat(ctx, bbOpts)
			diagRes.Bufferbloat = &bb
			diagRes.Checks = append(diagRes.Checks, bbCheck)
			opts.emit("bufferbloat", "done", summarizeBB(bb))
		} else {
			bb := diagnose.BufferbloatResult{Grade: "unknown", Error: skipReason}
			diagRes.Bufferbloat = &bb
			diagRes.Checks = append(diagRes.Checks, diagnose.CheckResult{
				ID: "bufferbloat", Title: "Bufferbloat（空闲 vs 满载延迟）", Status: "skip", Severity: "info",
				Evidence: []string{bb.Error}, Metrics: map[string]any{"grade": "unknown"}, Error: bb.Error,
			})
			opts.emit("bufferbloat", "done", bb.Error)
		}
	}

	// 4) 推断
	if ctx.Err() == nil {
		opts.emit("infer", "start", "根据证据推断瓶颈 ...")
	}
	thresholds := opts.Thresholds
	findings := infer.Evaluate(infer.Input{Diagnosis: diagRes, Speed: speedRes, Thresholds: thresholds})
	if ctx.Err() == nil {
		opts.emit("infer", "done", fmt.Sprintf("推断完成，共 %d 条结论", len(findings)))
	}

	cancelled := ctx.Err() != nil
	if cancelled {
		opts.emit("done", "cancelled", "体检已取消")
	} else {
		opts.emit("done", "done", "体检完成")
	}

	rep := report.Build(report.BuildInput{
		Diagnosis:   diagRes,
		Speed:       speedRes,
		Findings:    findings,
		Warnings:    warnings,
		Failures:    failures,
		Cancelled:   cancelled,
		StartedAt:   start,
		FinishedAt:  time.Now(),
		ToolVersion: toolVersion,
	})
	if ctx.Err() != nil {
		return rep, ctx.Err()
	}
	return rep, nil
}

func summarizeBB(bb diagnose.BufferbloatResult) string {
	if bb.Grade == "unknown" || bb.Grade == "" {
		if bb.Error != "" {
			return "Bufferbloat 未完成: " + bb.Error
		}
		return "Bufferbloat 未完成"
	}
	return fmt.Sprintf("空闲 %.2f ms → 满载 %.2f ms（增量 %+.2f ms，评级 %s）", bb.IdleAvgMs, bb.LoadedAvgMs, bb.DeltaMs, bb.Grade)
}
