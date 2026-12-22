package report

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html/template"
	"strings"
	"time"

	"github.com/Rjokka/Net-Doctor/internal/diagnose"
	"github.com/Rjokka/Net-Doctor/internal/infer"
	"github.com/Rjokka/Net-Doctor/internal/speed"
)

// Render 按格式（json / md / html）导出报告。
func Render(format string, r *Report) ([]byte, error) {
	switch strings.ToLower(format) {
	case "json":
		return RenderJSON(r)
	case "md", "markdown":
		return []byte(RenderMarkdown(r)), nil
	case "html":
		return []byte(RenderHTML(r)), nil
	default:
		return nil, fmt.Errorf("不支持的报告格式 %q（支持 json、md、html）", format)
	}
}

// RenderJSON 导出缩进 JSON。
func RenderJSON(r *Report) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(r); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func severityLabel(s string) string {
	switch s {
	case "critical":
		return "严重"
	case "warn":
		return "警告"
	default:
		return "提示"
	}
}

func statusLabel(s string) string {
	switch s {
	case "ok":
		return "通过"
	case "warn":
		return "警告"
	case "fail":
		return "失败"
	case "skip":
		return "跳过"
	default:
		return s
	}
}

func riskLabel(s string) string {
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

func confidenceLabel(s string) string {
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

func fmtTime(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	return t.Local().Format("2006-01-02 15:04:05 MST")
}

// RenderMarkdown 导出 Markdown 报告。
func RenderMarkdown(r *Report) string {
	if r == nil {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# NetDoctor 网络体检报告\n\n")
	fmt.Fprintf(&b, "- 报告 ID：`%s`\n", r.ID)
	fmt.Fprintf(&b, "- 生成时间：%s\n", fmtTime(r.GeneratedAt))
	fmt.Fprintf(&b, "- 工具版本：%s\n", r.ToolVersion)
	fmt.Fprintf(&b, "- 总分：**%d / 100**（%s）\n", r.Summary.Score, r.Summary.Grade)
	fmt.Fprintf(&b, "- 结论：%s\n", r.Summary.Headline)
	if r.Masked {
		fmt.Fprintf(&b, "- 隐私：已脱敏（MAC 地址与公网 IP 默认隐藏）\n")
	} else {
		fmt.Fprintf(&b, "- 隐私：未脱敏（已显式开启显示敏感信息）\n")
	}
	if r.Cancelled {
		fmt.Fprintf(&b, "- 状态：**体检被取消，以下为部分结果**\n")
	}
	b.WriteString("\n")

	b.WriteString("## 分项得分\n\n")
	b.WriteString("| 项目 | 得分 |\n| --- | --- |\n")
	fmt.Fprintf(&b, "| 连通性 | %d |\n", r.Summary.SubScores.Connectivity)
	fmt.Fprintf(&b, "| DNS | %d |\n", r.Summary.SubScores.DNS)
	fmt.Fprintf(&b, "| 延迟/抖动 | %d |\n", r.Summary.SubScores.Latency)
	fmt.Fprintf(&b, "| 下载 | %d |\n", r.Summary.SubScores.Download)
	fmt.Fprintf(&b, "| 上传 | %d |\n", r.Summary.SubScores.Upload)
	fmt.Fprintf(&b, "| Bufferbloat | %d |\n", r.Summary.SubScores.Bufferbloat)
	b.WriteString("\n")

	b.WriteString("## 推断结论\n\n")
	if len(r.Findings) == 0 {
		b.WriteString("未发现明显瓶颈或异常。\n\n")
	}
	for i, f := range r.Findings {
		fmt.Fprintf(&b, "### %d. [%s] %s\n\n", i+1, severityLabel(f.Severity), f.Hypothesis)
		fmt.Fprintf(&b, "- 规则：`%s`\n- 严重程度：%s\n- 置信度：%s\n\n", f.RuleID, severityLabel(f.Severity), confidenceLabel(f.Confidence))
		b.WriteString("**证据**\n\n")
		for _, ev := range f.Evidence {
			fmt.Fprintf(&b, "- %s：%s\n", ev.Label, ev.Value)
		}
		b.WriteString("\n**建议**\n\n")
		if len(f.Suggestion.Steps) > 0 {
			for j, step := range f.Suggestion.Steps {
				fmt.Fprintf(&b, "%d. %s\n", j+1, step)
			}
		}
		fmt.Fprintf(&b, "\n风险等级：**%s**\n\n", riskLabel(f.Suggestion.Risk))
		if len(f.Suggestion.Commands) > 0 {
			b.WriteString("可复制命令（请自行确认后执行）：\n\n```bash\n")
			for _, cmd := range f.Suggestion.Commands {
				b.WriteString(cmd + "\n")
			}
			b.WriteString("```\n\n")
		}
	}

	if r.Speed != nil {
		b.WriteString("## 测速结果\n\n")
		if r.Speed.Latency != nil && len(r.Speed.Latency.Targets) > 0 {
			b.WriteString("### 延迟 / 抖动 / 丢包\n\n")
			b.WriteString("| 目标 | 方式 | 发送 | 接收 | 丢包 | 最小(ms) | 平均(ms) | P95(ms) | 抖动(ms) |\n| --- | --- | --- | --- | --- | --- | --- | --- | --- |\n")
			for _, t := range r.Speed.Latency.Targets {
				fmt.Fprintf(&b, "| %s | %s | %d | %d | %.1f%% | %.2f | %.2f | %.2f | %.2f |\n",
					t.Name, t.Method, t.Sent, t.Received, t.LossPct, t.MinMs, t.AvgMs, t.P95Ms, t.JitterMs)
			}
			b.WriteString("\n")
		}
		if dl := r.Speed.Download; dl != nil {
			b.WriteString("### 下载\n\n")
			fmt.Fprintf(&b, "- 节点：%s\n- 多连接（%d）：平均 %.2f Mbps，峰值 %.2f Mbps，数据 %.1f MB\n",
				dl.Node, dl.Multi.Connections, dl.Multi.Mbps, dl.Multi.PeakMbps, float64(dl.Multi.Bytes)/(1024*1024))
			if dl.Single != nil {
				fmt.Fprintf(&b, "- 单连接（1）：平均 %.2f Mbps，峰值 %.2f Mbps\n", dl.Single.Mbps, dl.Single.PeakMbps)
			}
			if dl.SingleToMultiRatio != nil {
				fmt.Fprintf(&b, "- 单/多连接比：%.1f%%\n", *dl.SingleToMultiRatio*100)
			}
			b.WriteString("\n")
		}
		if up := r.Speed.Upload; up != nil {
			b.WriteString("### 上传\n\n")
			fmt.Fprintf(&b, "- 节点：%s\n- 连接数（%d）：平均 %.2f Mbps，峰值 %.2f Mbps，数据 %.1f MB\n\n",
				up.Node, up.Connections, up.Mbps, up.PeakMbps, float64(up.Bytes)/(1024*1024))
		}
	}

	if r.Diagnosis != nil && len(r.Diagnosis.Checks) > 0 {
		b.WriteString("## 诊断明细\n\n")
		b.WriteString("| 检查项 | 状态 | 严重程度 | 说明 |\n| --- | --- | --- | --- |\n")
		for _, c := range r.Diagnosis.Checks {
			desc := strings.Join(c.Evidence, "；")
			if c.Error != "" {
				if desc != "" {
					desc += "；"
				}
				desc += c.Error
			}
			desc = strings.ReplaceAll(desc, "|", "\\|")
			desc = strings.ReplaceAll(desc, "\n", " ")
			fmt.Fprintf(&b, "| %s | %s | %s | %s |\n", c.Title, statusLabel(c.Status), severityLabel(c.Severity), desc)
		}
		b.WriteString("\n")
	}

	if r.Diagnosis != nil && r.Diagnosis.Bufferbloat != nil {
		bb := r.Diagnosis.Bufferbloat
		if bb.Grade != "unknown" && bb.Grade != "" {
			b.WriteString("## Bufferbloat\n\n")
			fmt.Fprintf(&b, "- 节点：%s\n- 空闲延迟：%.2f ms\n- 满载延迟：%.2f ms\n- 延迟增量：%+.2f ms（评级 %s）\n\n",
				bb.Node, bb.IdleAvgMs, bb.LoadedAvgMs, bb.DeltaMs, bb.Grade)
		}
	}

	if len(r.Warnings) > 0 || len(r.Failures) > 0 {
		b.WriteString("## 警告与失败\n\n")
		for _, w := range r.Warnings {
			fmt.Fprintf(&b, "- 警告：%s\n", w)
		}
		for _, f := range r.Failures {
			fmt.Fprintf(&b, "- 失败：%s\n", f)
		}
		b.WriteString("\n")
	}

	b.WriteString("## 环境\n\n")
	fmt.Fprintf(&b, "- 系统：%s/%s\n", r.Environment.OS, r.Environment.Arch)
	if r.Environment.Hostname != "" {
		fmt.Fprintf(&b, "- 主机名：%s\n", r.Environment.Hostname)
	}
	b.WriteString("\n---\n\n")
	b.WriteString("> 声明：NetDoctor 只做只读诊断，不会自动修改任何系统网络设置（DNS、代理、MTU、路由、注册表、防火墙等）。所有建议与命令需自行确认后手动执行。\n")
	return b.String()
}

type htmlFindingView struct {
	Finding        infer.Finding
	SeverityLabel  string
	ConfidenceText string
	RiskText       string
}

type htmlCheckView struct {
	Check        diagnose.CheckResult
	StatusText   string
	SeverityText string
}

type htmlData struct {
	Report     *Report
	Generated  string
	Findings   []htmlFindingView
	Checks     []htmlCheckView
	Latency    []speed.LatencyTarget
	SubScores  []subScoreRow
	ScoreDash  string
	MaskedText string
}

const reportHTMLTemplate = `<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>NetDoctor 体检报告 {{.Report.ID}}</title>
<style>
:root{--bg:#f4f7fb;--card:#fff;--text:#14213d;--muted:#5c6b82;--line:#e3e9f2;--brand:#0b6bcb;--ok:#15803d;--warn:#b45309;--crit:#b91c1c;--info:#0e7490}
*{box-sizing:border-box}body{margin:0;font-family:-apple-system,BlinkMacSystemFont,"Segoe UI","PingFang SC","Microsoft YaHei",sans-serif;background:var(--bg);color:var(--text);line-height:1.6}
.wrap{max-width:1080px;margin:0 auto;padding:28px 18px 60px}
header.hero{background:linear-gradient(135deg,#0b3b75,#0b6bcb);color:#fff;border-radius:18px;padding:26px 28px;display:flex;gap:24px;align-items:center;flex-wrap:wrap;box-shadow:0 12px 30px rgba(11,59,117,.18)}
.hero h1{margin:0 0 6px;font-size:26px}.hero p{margin:2px 0;opacity:.9;font-size:14px}
.ring{position:relative;width:132px;height:132px;flex:0 0 auto}
.ring svg{transform:rotate(-90deg)}.ring .num{position:absolute;inset:0;display:flex;flex-direction:column;align-items:center;justify-content:center}
.ring .num b{font-size:36px;line-height:1}.ring .num span{font-size:12px;opacity:.85}
.notice{background:#fff7ed;border:1px solid #fed7aa;color:#9a3412;border-radius:12px;padding:12px 16px;margin:18px 0;font-size:14px}
.grid{display:grid;gap:16px}.cols-2{grid-template-columns:repeat(auto-fit,minmax(300px,1fr))}
.card{background:var(--card);border:1px solid var(--line);border-radius:14px;padding:18px 20px;box-shadow:0 2px 8px rgba(20,33,61,.04)}
.card h2{margin:0 0 12px;font-size:18px}.card h3{margin:16px 0 8px;font-size:15px;color:var(--muted)}
.subscore{display:flex;align-items:center;gap:10px;margin:8px 0;font-size:14px}.subscore .name{width:90px;color:var(--muted)}.bar{flex:1;height:9px;background:#eef2f8;border-radius:99px;overflow:hidden}.bar i{display:block;height:100%;background:linear-gradient(90deg,#0b6bcb,#22a6b3);border-radius:99px}.subscore b{width:34px;text-align:right}
.badge{display:inline-block;padding:2px 9px;border-radius:99px;font-size:12px;font-weight:600;white-space:nowrap}
.b-critical{background:#fee2e2;color:var(--crit)}.b-warn{background:#fef3c7;color:var(--warn)}.b-info{background:#e0f2fe;color:#075985}
.b-ok{background:#dcfce7;color:var(--ok)}.b-skip{background:#eef2f7;color:var(--muted)}
.finding{border-left:4px solid var(--line);padding:12px 14px;margin:12px 0;border-radius:8px;background:#fbfcfe}
.finding.critical{border-left-color:var(--crit)}.finding.warn{border-left-color:#d97706}.finding.info{border-left-color:#0891b2}
.finding h3{margin:0 0 6px;font-size:16px;color:var(--text)}.meta{font-size:12px;color:var(--muted);margin-bottom:8px}
details{margin-top:8px}summary{cursor:pointer;color:var(--brand);font-size:14px;font-weight:600}
ul.evidence{margin:8px 0;padding-left:20px}ul.evidence li{font-size:13px;color:#334155}
pre{background:#0f172a;color:#e2e8f0;padding:10px 12px;border-radius:8px;overflow:auto;font-size:12px}
table{width:100%;border-collapse:collapse;font-size:13px}th,td{text-align:left;padding:8px 10px;border-bottom:1px solid var(--line)}th{color:var(--muted);font-weight:600}
.muted{color:var(--muted);font-size:13px}footer{margin-top:26px;color:var(--muted);font-size:12px;text-align:center}
.metric{display:flex;justify-content:space-between;padding:6px 0;border-bottom:1px dashed var(--line);font-size:14px}
</style>
</head>
<body>
<div class="wrap">
<header class="hero">
  <div class="ring">
    <svg width="132" height="132" viewBox="0 0 132 132">
      <circle cx="66" cy="66" r="54" fill="none" stroke="rgba(255,255,255,.22)" stroke-width="11"></circle>
      <circle cx="66" cy="66" r="54" fill="none" stroke="#7dd3fc" stroke-width="11" stroke-linecap="round" stroke-dasharray="339.29" stroke-dashoffset="{{.ScoreDash}}"></circle>
    </svg>
    <div class="num"><b>{{.Report.Summary.Score}}</b><span>/ 100</span></div>
  </div>
  <div>
    <h1>NetDoctor 网络体检报告</h1>
    <p>总分等级：{{.Report.Summary.Grade}} · {{.Report.Summary.Headline}}</p>
    <p>报告 ID：{{.Report.ID}} · 生成时间：{{.Generated}}</p>
    <p>工具版本：{{.Report.ToolVersion}} · {{.MaskedText}}</p>
  </div>
</header>

<div class="notice">本工具只做只读诊断，不会自动修改任何系统网络设置（DNS、代理、MTU、路由、注册表、防火墙等）。以下建议与命令需自行确认后手动执行。</div>

<div class="grid cols-2">
  <section class="card">
    <h2>分项得分</h2>
    {{range .SubScores}}
    <div class="subscore"><span class="name">{{.Name}}</span><span class="bar"><i style="width:{{.Score}}%"></i></span><b>{{.Score}}</b></div>
    {{end}}
  </section>
  <section class="card">
    <h2>测速摘要</h2>
    {{if .Report.Speed}}
      {{if .Report.Speed.Download}}
      <div class="metric"><span>下载（多连接 {{.Report.Speed.Download.Multi.Connections}}）</span><b>{{printf "%.2f" .Report.Speed.Download.Multi.Mbps}} Mbps</b></div>
      {{if .Report.Speed.Download.Single}}<div class="metric"><span>下载（单连接）</span><b>{{printf "%.2f" .Report.Speed.Download.Single.Mbps}} Mbps</b></div>{{end}}
      {{end}}
      {{if .Report.Speed.Upload}}<div class="metric"><span>上传（{{.Report.Speed.Upload.Connections}} 连接）</span><b>{{printf "%.2f" .Report.Speed.Upload.Mbps}} Mbps</b></div>{{end}}
      <div class="metric"><span>测速节点</span><b>{{.Report.Speed.Node.Name}}</b></div>
    {{else}}<p class="muted">本次报告未包含测速结果。</p>{{end}}
  </section>
</div>

<section class="card" style="margin-top:16px">
  <h2>推断结论（{{len .Findings}}）</h2>
  {{if not .Findings}}<p class="muted">未发现明显瓶颈或异常。</p>{{end}}
  {{range .Findings}}
  <div class="finding {{.Finding.Severity}}">
    <h3><span class="badge b-{{.Finding.Severity}}">{{.SeverityLabel}}</span> {{.Finding.Hypothesis}}</h3>
    <div class="meta">规则：{{.Finding.RuleID}} · 置信度：{{.ConfidenceText}} · 建议风险：{{.RiskText}}</div>
    <details {{if eq .Finding.Severity "critical"}}open{{end}}>
      <summary>展开证据与建议</summary>
      <ul class="evidence">{{range .Finding.Evidence}}<li><b>{{.Label}}</b>：{{.Value}}</li>{{end}}</ul>
      <h3>建议步骤</h3>
      <ol>{{range .Finding.Suggestion.Steps}}<li>{{.}}</li>{{end}}</ol>
      {{if .Finding.Suggestion.Commands}}
      <h3>可复制命令（只读/需自行确认）</h3>
      <pre>{{range .Finding.Suggestion.Commands}}{{.}}
{{end}}</pre>
      {{end}}
    </details>
  </div>
  {{end}}
</section>

{{if .Latency}}
<section class="card" style="margin-top:16px">
  <h2>延迟 / 抖动 / 丢包</h2>
  <table>
    <thead><tr><th>目标</th><th>方式</th><th>发送</th><th>接收</th><th>丢包</th><th>最小(ms)</th><th>平均(ms)</th><th>P95(ms)</th><th>抖动(ms)</th></tr></thead>
    <tbody>{{range .Latency}}<tr><td>{{.Name}}</td><td>{{.Method}}</td><td>{{.Sent}}</td><td>{{.Received}}</td><td>{{printf "%.1f" .LossPct}}%</td><td>{{printf "%.2f" .MinMs}}</td><td>{{printf "%.2f" .AvgMs}}</td><td>{{printf "%.2f" .P95Ms}}</td><td>{{printf "%.2f" .JitterMs}}</td></tr>{{end}}</tbody>
  </table>
</section>
{{end}}

{{if .Checks}}
<section class="card" style="margin-top:16px">
  <h2>诊断明细</h2>
  <table>
    <thead><tr><th>检查项</th><th>状态</th><th>严重程度</th><th>证据</th></tr></thead>
    <tbody>
    {{range .Checks}}
      <tr>
        <td>{{.Check.Title}}</td>
        <td><span class="badge b-{{.Check.Status}}">{{.StatusText}}</span></td>
        <td>{{.SeverityText}}</td>
        <td>{{range .Check.Evidence}}<div>· {{.}}</div>{{end}}{{if .Check.Error}}<div><b>错误：</b>{{.Check.Error}}</div>{{end}}</td>
      </tr>
    {{end}}
    </tbody>
  </table>
</section>
{{end}}

{{if .Report.Warnings}}
<section class="card" style="margin-top:16px">
  <h2>警告</h2>
  <ul>{{range .Report.Warnings}}<li>{{.}}</li>{{end}}</ul>
</section>
{{end}}

<footer>
  <p>NetDoctor 只诊断、不自动修复 · 报告默认脱敏 MAC 与公网 IP · 系统 {{.Report.Environment.OS}}/{{.Report.Environment.Arch}}</p>
</footer>
</div>
</body>
</html>
`

type subScoreRow struct {
	Name  string
	Score int
}

// RenderHTML 导出自包含 HTML 报告。
func RenderHTML(r *Report) string {
	if r == nil {
		return ""
	}
	dash := 339.29 * (1 - float64(clampScore(r.Summary.Score))/100)
	if dash < 0 {
		dash = 0
	}
	data := htmlData{
		Report:    r,
		Generated: fmtTime(r.GeneratedAt),
		ScoreDash: fmt.Sprintf("%.2f", dash),
		MaskedText: func() string {
			if r.Masked {
				return "已脱敏（MAC/公网 IP 默认隐藏）"
			}
			return "未脱敏（已显式开启显示敏感信息）"
		}(),
		SubScores: []subScoreRow{
			{"连通性", r.Summary.SubScores.Connectivity},
			{"DNS", r.Summary.SubScores.DNS},
			{"延迟/抖动", r.Summary.SubScores.Latency},
			{"下载", r.Summary.SubScores.Download},
			{"上传", r.Summary.SubScores.Upload},
			{"Bufferbloat", r.Summary.SubScores.Bufferbloat},
		},
	}
	for _, f := range r.Findings {
		data.Findings = append(data.Findings, htmlFindingView{
			Finding:        f,
			SeverityLabel:  severityLabel(f.Severity),
			ConfidenceText: confidenceLabel(f.Confidence),
			RiskText:       riskLabel(f.Suggestion.Risk),
		})
	}
	if r.Speed != nil && r.Speed.Latency != nil {
		data.Latency = r.Speed.Latency.Targets
	}
	if r.Diagnosis != nil {
		for _, c := range r.Diagnosis.Checks {
			data.Checks = append(data.Checks, htmlCheckView{
				Check:        c,
				StatusText:   statusLabel(c.Status),
				SeverityText: severityLabel(c.Severity),
			})
		}
	}
	tpl := template.Must(template.New("report").Parse(reportHTMLTemplate))
	var buf bytes.Buffer
	if err := tpl.Execute(&buf, data); err != nil {
		return "<html><body><h1>报告渲染失败</h1><p>" + template.HTMLEscapeString(err.Error()) + "</p></body></html>"
	}
	return buf.String()
}
