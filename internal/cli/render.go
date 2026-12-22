package cli

import (
	"fmt"
	"io"
	"strings"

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
