package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/Rjokka/Net-Doctor/internal/diagnose"
	"github.com/Rjokka/Net-Doctor/internal/report"
	"github.com/Rjokka/Net-Doctor/internal/speed"
	"github.com/Rjokka/Net-Doctor/internal/version"
)

type palette struct {
	enabled bool
}

func (p palette) color(code, s string) string {
	if !p.enabled || s == "" {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

func (p palette) bold(s string) string   { return p.color("1", s) }
func (p palette) dim(s string) string    { return p.color("2", s) }
func (p palette) red(s string) string    { return p.color("31", s) }
func (p palette) green(s string) string  { return p.color("32", s) }
func (p palette) yellow(s string) string { return p.color("33", s) }
func (p palette) cyan(s string) string   { return p.color("36", s) }

func renderProgress(w io.Writer, ev speed.ProgressEvent, color bool) {
	p := palette{enabled: color}
	line := fmt.Sprintf("[%s] %s", phaseLabel(ev.Phase), ev.Message)
	switch ev.Status {
	case "failed":
		line = p.red(line)
	case "done":
		line = p.green(line)
	case "cancelled":
		line = p.yellow(line)
	default:
		line = p.cyan(line)
	}
	fmt.Fprintln(w, line)
}

func phaseLabel(phase string) string {
	switch phase {
	case "init":
		return "初始化"
	case "node":
		return "节点"
	case "latency":
		return "延迟"
	case "download":
		return "下载"
	case "upload":
		return "上传"
	case "done":
		return "完成"
	case "connectivity":
		return "连通性"
	case "dns":
		return "DNS"
	case "connections":
		return "连接数"
	case "route":
		return "路由"
	case "bufferbloat":
		return "Bufferbloat"
	case "infer":
		return "推断"
	case "check":
		return "体检"
	default:
		if phase == "" {
			return "信息"
		}
		return phase
	}
}

// renderSpeed 渲染人类可读的测速摘要。
func renderSpeed(w io.Writer, res *speed.Result, color bool) {
	p := palette{enabled: color}

	fmt.Fprintf(w, "%s %s | 测速时间 %s | 总耗时 %.1fs\n",
		p.bold("NetDoctor"), version.Version,
		res.StartedAt.Local().Format("2006-01-02 15:04:05 MST"),
		res.TotalDurationSeconds)

	if res.Node.Name != "" {
		fmt.Fprintf(w, "测速节点: %s\n", p.cyan(res.Node.Name))
		printNodeURL(w, "延迟 URL", res.Node.LatencyURL)
		printNodeURL(w, "下载 URL", res.Node.DownloadURL)
		printNodeURL(w, "上传 URL", res.Node.UploadURL)
	}

	if res.Latency != nil {
		renderLatency(w, res.Latency, p)
	}
	if res.Download != nil {
		renderDownload(w, res.Download, p)
	}
	if res.Upload != nil {
		renderUpload(w, res.Upload, p)
	}
	if len(res.NodeFallbacks) > 0 {
		fmt.Fprintln(w)
		fmt.Fprintln(w, p.cyan("── 节点回退 ──"))
		for _, f := range res.NodeFallbacks {
			fmt.Fprintf(w, "  %s → %s [%s] %s\n", f.From, f.To, phaseLabel(f.Phase), f.Reason)
		}
	}
	if len(res.Warnings) > 0 {
		fmt.Fprintln(w)
		fmt.Fprintln(w, p.yellow("── 警告 ──"))
		for _, warn := range res.Warnings {
			fmt.Fprintf(w, "  %s %s\n", p.yellow("!"), warn)
		}
	}
	if len(res.Failures) > 0 {
		fmt.Fprintln(w)
		fmt.Fprintln(w, p.red("── 失败 ──"))
		for _, fail := range res.Failures {
			fmt.Fprintf(w, "  %s %s\n", p.red("✗"), fail)
		}
	}
	if res.Cancelled {
		fmt.Fprintln(w)
		fmt.Fprintln(w, p.yellow("测速被取消，以上为取消前的部分结果。"))
	}
}

// renderCheck 渲染人类可读的体检报告摘要。
func renderCheck(w io.Writer, r *report.Report, color bool) {
	p := palette{enabled: color}
	fmt.Fprintf(w, "%s | 体检时间 %s | 耗时 %.1fs | 报告 ID %s\n",
		p.bold("NetDoctor 体检"), r.StartedAt.Local().Format("2006-01-02 15:04:05 MST"), float64(r.DurationMs)/1000, r.ID)
	if r.Masked {
		fmt.Fprintln(w, p.dim("提示: 只读诊断，不会修改任何系统网络设置；MAC 与公网 IP 默认脱敏（--show-sensitive 可显示）。"))
	} else {
		fmt.Fprintln(w, p.dim("提示: 只读诊断，不会修改任何系统网络设置；当前显示未脱敏信息。"))
	}
	if r.Cancelled {
		fmt.Fprintln(w, p.yellow("注意: 体检被取消，以下为取消前的部分结果。"))
	}

	scorePaint := p.green
	if r.Summary.Score < 75 {
		scorePaint = p.yellow
	}
	if r.Summary.Score < 60 {
		scorePaint = p.red
	}
	fmt.Fprintf(w, "\n总分: %s — %s\n", scorePaint(fmt.Sprintf("%d/100（%s）", r.Summary.Score, r.Summary.Grade)), r.Summary.Headline)
	fmt.Fprintf(w, "分项: 连通性 %d | DNS %d | 延迟 %d | 下载 %d | 上传 %d | Bufferbloat %d\n",
		r.Summary.SubScores.Connectivity, r.Summary.SubScores.DNS, r.Summary.SubScores.Latency,
		r.Summary.SubScores.Download, r.Summary.SubScores.Upload, r.Summary.SubScores.Bufferbloat)

	if r.Speed != nil {
		fmt.Fprintln(w)
		fmt.Fprintln(w, p.cyan("── 测速摘要 ──"))
		if dl := r.Speed.Download; dl != nil {
			line := fmt.Sprintf("  下载（多连接 %d）: 平均 %.2f Mbps，峰值 %.2f Mbps", dl.Multi.Connections, dl.Multi.Mbps, dl.Multi.PeakMbps)
			if dl.Single != nil {
				line += fmt.Sprintf("；单连接 %.2f Mbps", dl.Single.Mbps)
			}
			fmt.Fprintln(w, line)
		}
		if up := r.Speed.Upload; up != nil {
			fmt.Fprintf(w, "  上传（%d 连接）: 平均 %.2f Mbps，峰值 %.2f Mbps\n", up.Connections, up.Mbps, up.PeakMbps)
		}
		if r.Speed.Latency != nil {
			for _, t := range r.Speed.Latency.Targets {
				if t.Received > 0 {
					fmt.Fprintf(w, "  %s: 平均 %.2f ms，P95 %.2f ms，抖动 %.2f ms，丢包 %.1f%%\n", t.Name, t.AvgMs, t.P95Ms, t.JitterMs, t.LossPct)
				} else if t.Sent > 0 {
					fmt.Fprintf(w, "  %s: 不可达（%s）\n", t.Name, t.Error)
				}
			}
		}
	}

	fmt.Fprintln(w)
	fmt.Fprintf(w, "%s（%d 条）\n", p.cyan("── 推断结论 ──"), len(r.Findings))
	if len(r.Findings) == 0 {
		fmt.Fprintln(w, "  未发现明显瓶颈或异常。")
	}
	for i, f := range r.Findings {
		paint := p.cyan
		switch f.Severity {
		case "critical":
			paint = p.red
		case "warn":
			paint = p.yellow
		}
		fmt.Fprintf(w, "\n  %d. %s %s（置信度: %s）\n", i+1, paint("["+severityLabelCN(f.Severity)+"]"), f.Hypothesis, confidenceLabelCN(f.Confidence))
		for _, ev := range f.Evidence {
			fmt.Fprintf(w, "     证据: %s: %s\n", ev.Label, ev.Value)
		}
		if len(f.Suggestion.Steps) > 0 {
			fmt.Fprintf(w, "     建议（风险: %s）:\n", riskLabelCN(f.Suggestion.Risk))
			for _, step := range f.Suggestion.Steps {
				fmt.Fprintf(w, "       - %s\n", step)
			}
		}
		if len(f.Suggestion.Commands) > 0 {
			for _, cmd := range f.Suggestion.Commands {
				fmt.Fprintf(w, "       命令: %s\n", p.dim(cmd))
			}
		}
	}
	if len(r.Warnings) > 0 {
		fmt.Fprintln(w)
		fmt.Fprintln(w, p.yellow("── 警告 ──"))
		for _, warn := range r.Warnings {
			fmt.Fprintf(w, "  ! %s\n", warn)
		}
	}
	if len(r.Failures) > 0 {
		fmt.Fprintln(w)
		fmt.Fprintln(w, p.red("── 失败 ──"))
		for _, fail := range r.Failures {
			fmt.Fprintf(w, "  ✗ %s\n", fail)
		}
	}
	fmt.Fprintln(w)
	fmt.Fprintf(w, "%s 导出报告: net-doctor report --format html -o report.html（ID: %s）\n", p.dim("提示:"), r.ID)
}

func severityLabelCN(s string) string {
	switch s {
	case "critical":
		return "严重"
	case "warn":
		return "警告"
	default:
		return "提示"
	}
}

func confidenceLabelCN(s string) string {
	switch s {
	case "high":
		return "高"
	case "medium":
		return "中"
	case "low":
		return "低"
	default:
		return s
	}
}

func riskLabelCN(s string) string {
	switch s {
	case "low":
		return "低"
	case "medium":
		return "中"
	case "high":
		return "高"
	default:
		return s
	}
}

// renderDiagnose 渲染人类可读的诊断摘要。
func renderDiagnose(w io.Writer, res *diagnose.Result, color bool) {
	p := palette{enabled: color}
	fmt.Fprintf(w, "%s | 诊断时间 %s | 耗时 %.1fs\n",
		p.bold("NetDoctor 诊断"),
		res.StartedAt.Local().Format("2006-01-02 15:04:05 MST"),
		float64(res.DurationMs)/1000)
	fmt.Fprintln(w, p.dim("提示: 本工具只做只读诊断，不会修改任何系统网络设置。"))

	counts := map[string]int{}
	for _, c := range res.Checks {
		counts[c.Status]++
	}
	fmt.Fprintf(w, "检查项: 通过 %d，警告 %d，失败 %d，跳过 %d\n", counts["ok"], counts["warn"], counts["fail"], counts["skip"])

	for _, c := range res.Checks {
		icon, label, paint := checkStyle(c.Status, p)
		fmt.Fprintf(w, "\n%s %s %s\n", paint(icon), p.bold(c.Title), paint("["+label+"]"))
		for _, ev := range c.Evidence {
			fmt.Fprintf(w, "  - %s\n", ev)
		}
		if c.Error != "" {
			fmt.Fprintf(w, "  %s\n", p.yellow("! "+c.Error))
		}
	}
	if len(res.Warnings) > 0 {
		fmt.Fprintln(w)
		fmt.Fprintln(w, p.yellow("── 警告 ──"))
		for _, warn := range res.Warnings {
			fmt.Fprintf(w, "  %s %s\n", p.yellow("!"), warn)
		}
	}
}

func checkStyle(status string, p palette) (icon, label string, paint func(string) string) {
	switch status {
	case "ok":
		return "✓", "通过", p.green
	case "warn":
		return "!", "警告", p.yellow
	case "fail":
		return "✗", "失败", p.red
	case "skip":
		return "-", "跳过", p.dim
	default:
		return "·", status, p.cyan
	}
}

func printNodeURL(w io.Writer, label, raw string) {
	if raw == "" {
		raw = "（未配置）"
	}
	fmt.Fprintf(w, "  %s: %s\n", label, raw)
}

func renderLatency(w io.Writer, lat *speed.LatencyResult, p palette) {
	fmt.Fprintln(w)
	fmt.Fprintln(w, p.cyan("── 延迟 / 抖动 / 丢包 ──"))
	if len(lat.Targets) == 0 {
		fmt.Fprintln(w, "  （无探测目标）")
		return
	}

	const (
		nameW   = 22
		methodW = 5
		addrW   = 38
	)
	fmt.Fprintf(w, "  %s %s %s %s %s %s %s %s %s %s\n",
		padRight("目标", nameW), padRight("方式", methodW), padRight("地址", addrW),
		padLeft("发送", 4), padLeft("接收", 4), padLeft("丢包", 7),
		padLeft("最小(ms)", 10), padLeft("平均(ms)", 10), padLeft("P95(ms)", 10), padLeft("抖动(ms)", 10))

	for _, t := range lat.Targets {
		method := string(t.Method)
		if method == "" {
			method = "-"
		}
		addr := t.Address
		if addr == "" {
			addr = "-"
		}
		loss := "-"
		if t.Sent > 0 {
			loss = fmt.Sprintf("%.1f%%", t.LossPct)
		}
		num := func(v float64) string {
			if t.Received == 0 {
				return "-"
			}
			return fmt.Sprintf("%.2f", v)
		}
		fmt.Fprintf(w, "  %s %s %s %s %s %s %s %s %s %s\n",
			padRight(truncateDisplay(t.Name, nameW), nameW),
			padRight(method, methodW),
			padRight(truncateDisplay(addr, addrW), addrW),
			padLeft(fmt.Sprintf("%d", t.Sent), 4),
			padLeft(fmt.Sprintf("%d", t.Received), 4),
			padLeft(loss, 7),
			padLeft(num(t.MinMs), 10),
			padLeft(num(t.AvgMs), 10),
			padLeft(num(t.P95Ms), 10),
			padLeft(num(t.JitterMs), 10))
	}
	if lat.Note != "" {
		fmt.Fprintf(w, "  %s\n", p.dim("说明: "+lat.Note))
	}
	for _, t := range lat.Targets {
		if t.Note != "" {
			fmt.Fprintf(w, "  %s\n", p.dim("· "+t.Name+": "+t.Note))
		}
		if t.Error != "" {
			fmt.Fprintf(w, "  %s\n", p.yellow("! "+t.Name+": "+t.Error))
		}
	}
}

func renderDownload(w io.Writer, d *speed.DownloadResult, p palette) {
	fmt.Fprintln(w)
	fmt.Fprintln(w, p.cyan("── 下载 ──"))
	fmt.Fprintf(w, "  节点: %s | 多连接数: %d | 单次请求: %s\n", d.Node, d.Multi.Connections, humanBytes(int64(d.ChunkBytes)))
	fmt.Fprintf(w, "  多连接 (%d): %s\n", d.Multi.Connections, formatThroughput(d.Multi))
	if d.Single != nil {
		fmt.Fprintf(w, "  单连接 (1): %s\n", formatThroughput(*d.Single))
		if d.SingleToMultiRatio != nil {
			ratio := *d.SingleToMultiRatio
			hint := "单连接与多连接接近"
			switch {
			case ratio < 0.5:
				hint = "单连接明显低于多连接（可能受单连接限速、高延迟或并发瓶颈影响，也可能是服务器侧限制）"
			case ratio > 1.1:
				hint = "单连接高于多连接（多连接未带来增益，可能存在并发限制或链路波动）"
			}
			fmt.Fprintf(w, "  单连接/多连接: %.1f%% — %s\n", ratio*100, hint)
		}
	} else if d.SingleError != "" {
		fmt.Fprintf(w, "  %s\n", p.yellow("单连接对比失败: "+d.SingleError))
	}
	fmt.Fprintf(w, "  曲线采样点: %d 个（完整采样点见 --json）\n", len(d.Multi.Samples))
}

func renderUpload(w io.Writer, u *speed.UploadResult, p palette) {
	fmt.Fprintln(w)
	fmt.Fprintln(w, p.cyan("── 上传 ──"))
	fmt.Fprintf(w, "  节点: %s | 连接数: %d | 单次请求: %s\n", u.Node, u.Connections, humanBytes(int64(u.ChunkBytes)))
	fmt.Fprintf(w, "  多连接 (%d): %s\n", u.Connections, formatThroughput(u.ThroughputResult))
	fmt.Fprintf(w, "  曲线采样点: %d 个（完整采样点见 --json）\n", len(u.Samples))
}

func formatThroughput(tr speed.ThroughputResult) string {
	return fmt.Sprintf("平均 %.2f Mbps | 峰值 %.2f Mbps | 数据 %s | 稳态 %.2fs",
		tr.Mbps, tr.PeakMbps, humanBytes(tr.Bytes), tr.ElapsedSeconds)
}

func humanBytes(n int64) string {
	if n < 0 {
		return "-"
	}
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for v := n / unit; v >= unit; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}

func runeWidth(r rune) int {
	switch {
	case r >= 0x1100 && r <= 0x115f,
		r == 0x2329, r == 0x232a,
		r >= 0x2e80 && r <= 0xa4cf && r != 0x303f,
		r >= 0xac00 && r <= 0xd7a3,
		r >= 0xf900 && r <= 0xfaff,
		r >= 0xfe10 && r <= 0xfe19,
		r >= 0xfe30 && r <= 0xfe6f,
		r >= 0xff00 && r <= 0xff60,
		r >= 0xffe0 && r <= 0xffe6,
		r >= 0x20000 && r <= 0x3fffd:
		return 2
	default:
		return 1
	}
}

func displayWidth(s string) int {
	width := 0
	for _, r := range s {
		width += runeWidth(r)
	}
	return width
}

func truncateDisplay(s string, maxWidth int) string {
	if displayWidth(s) <= maxWidth {
		return s
	}
	if maxWidth <= 1 {
		return "…"
	}
	var b strings.Builder
	cur := 0
	for _, r := range s {
		rw := runeWidth(r)
		if cur+rw > maxWidth-1 {
			break
		}
		b.WriteRune(r)
		cur += rw
	}
	b.WriteString("…")
	return b.String()
}

func padRight(s string, width int) string {
	gap := width - displayWidth(s)
	if gap <= 0 {
		return s
	}
	return s + strings.Repeat(" ", gap)
}

func padLeft(s string, width int) string {
	gap := width - displayWidth(s)
	if gap <= 0 {
		return s
	}
	return strings.Repeat(" ", gap) + s
}
