// Package cli 实现 NetDoctor 的命令行入口、参数解析与输出渲染。
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Rjokka/Net-Doctor/internal/check"
	"github.com/Rjokka/Net-Doctor/internal/config"
	"github.com/Rjokka/Net-Doctor/internal/diagnose"
	"github.com/Rjokka/Net-Doctor/internal/infer"
	"github.com/Rjokka/Net-Doctor/internal/report"
	"github.com/Rjokka/Net-Doctor/internal/server"
	"github.com/Rjokka/Net-Doctor/internal/speed"
	"github.com/Rjokka/Net-Doctor/internal/store"
	"github.com/Rjokka/Net-Doctor/internal/version"
	webui "github.com/Rjokka/Net-Doctor/internal/web"
)

const (
	// ExitOK 表示成功。
	ExitOK = 0
	// ExitError 表示运行失败（节点不可达、测速失败、配置错误等）。
	ExitError = 1
	// ExitUsage 表示命令行用法错误。
	ExitUsage = 2
	// ExitCancelled 表示用户中断。
	ExitCancelled = 130
)

type globals struct {
	json       bool
	noColor    bool
	timeout    time.Duration
	configPath string
}

func (g *globals) register(fs *flag.FlagSet) {
	fs.BoolVar(&g.json, "json", false, "以 JSON 输出结果")
	fs.BoolVar(&g.noColor, "no-color", false, "禁用彩色输出")
	fs.DurationVar(&g.timeout, "timeout", 0, "整体超时（如 60s；0 表示不限制，单次探测仍受各自超时约束）")
	fs.StringVar(&g.configPath, "config", "", "配置文件路径")
}

func mergeGlobals(root, sub globals) globals {
	out := sub
	if root.json {
		out.json = true
	}
	if root.noColor {
		out.noColor = true
	}
	if root.timeout != 0 {
		out.timeout = root.timeout
	}
	if root.configPath != "" {
		out.configPath = root.configPath
	}
	return out
}

// Run 执行 CLI 命令并返回退出码。
func Run(args []string, stdout, stderr io.Writer) int {
	return run(args, stdout, stderr, os.Getenv)
}

func run(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	if len(args) == 0 {
		printRootUsage(stdout)
		return ExitOK
	}
	if isHelpArg(args[0]) || args[0] == "help" {
		printRootUsage(stdout)
		return ExitOK
	}

	rootFS := flag.NewFlagSet("net-doctor", flag.ContinueOnError)
	rootFS.SetOutput(io.Discard)
	var root globals
	root.register(rootFS)
	rootFS.Usage = func() { printRootUsage(rootFS.Output()) }
	if err := rootFS.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			printRootUsage(stdout)
			return ExitOK
		}
		fmt.Fprintf(stderr, "参数错误: %v\n\n", err)
		printRootUsage(stderr)
		return ExitUsage
	}
	rest := rootFS.Args()
	if len(rest) == 0 {
		printRootUsage(stdout)
		return ExitOK
	}

	command := rest[0]
	commandArgs := rest[1:]
	switch command {
	case "speed":
		return cmdSpeed(commandArgs, root, stdout, stderr, getenv)
	case "diagnose":
		return cmdDiagnose(commandArgs, root, stdout, stderr, getenv)
	case "check":
		return cmdCheck(commandArgs, root, stdout, stderr, getenv)
	case "report":
		return cmdReport(commandArgs, root, stdout, stderr)
	case "server":
		return cmdServer(commandArgs, root, stdout, stderr)
	case "serve":
		return cmdServe(commandArgs, root, stdout, stderr)
	case "version":
		return cmdVersion(commandArgs, root, stdout, stderr)
	default:
		fmt.Fprintf(stderr, "未知命令: %s\n\n", command)
		printRootUsage(stderr)
		return ExitUsage
	}
}

func storeFromConfig(cfg *config.Config) (*store.Store, error) {
	if cfg != nil && strings.TrimSpace(cfg.Store.Dir) != "" {
		return store.New(cfg.Store.Dir)
	}
	return store.Default()
}

func buildThresholds(cfg *config.Config) infer.Thresholds {
	d := cfg.Diagnose
	return infer.Thresholds{
		WiFiWeakDBm:            d.WiFi.WeakSignalDBm,
		WiFiFairDBm:            d.WiFi.FairSignalDBm,
		WiredSlowMbps:          d.Wired.SlowLinkMbps,
		BufferbloatModerateMs:  float64(d.Bufferbloat.ModerateDeltaMs),
		BufferbloatSevereMs:    float64(d.Bufferbloat.SevereDeltaMs),
		LossWarnPct:            5,
		LossCriticalPct:        20,
		GatewayLatencyHighMs:   50,
		PublicLatencyHighMs:    150,
		PublicP95HighMs:        300,
		ConnectionsWarn:        d.Connections.WarnThreshold,
		ConnectionsCritical:    d.Connections.CriticalThreshold,
		SingleToMultiRatioWarn: 0.5,
		WiredMeasuredMinMbps:   80,
		WiredMeasuredMaxMbps:   115,
	}
}

func buildSpeedOptions(cfg *config.Config, download, upload bool) speed.Options {
	return speed.Options{
		Duration:          cfg.Speed.Duration.Std(),
		Warmup:            cfg.Speed.Warmup.Std(),
		Connections:       cfg.Speed.Connections,
		SingleCompare:     cfg.Speed.SingleConnectionCompare,
		Download:          download,
		Upload:            upload,
		ChunkBytes:        cfg.Speed.ChunkSize,
		UploadChunkBytes:  cfg.Speed.UploadChunkSize,
		SampleInterval:    cfg.Speed.SampleInterval.Std(),
		NodeSelectTimeout: cfg.Speed.NodeSelectTimeout.Std(),
		UseEnvProxy:       cfg.Speed.UseEnvProxy,
		Nodes:             mapNodes(cfg.Speed.Nodes),
		Latency: speed.LatencyOptions{
			Count:                  cfg.Speed.Latency.Count,
			Interval:               cfg.Speed.Latency.Interval.Std(),
			Timeout:                cfg.Speed.Latency.Timeout.Std(),
			MaxConsecutiveFailures: cfg.Speed.Latency.MaxConsecutiveFailures,
			IncludeGateway:         cfg.Speed.Latency.IncludeGateway,
			CustomTargets:          mapCustomTargets(cfg.Speed.Latency.CustomTargets),
		},
		ToolVersion: version.Version,
		UserAgent:   version.UserAgent(),
	}
}

func cmdCheck(args []string, root globals, stdout, stderr io.Writer, getenv func(string) string) int {
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	fs.SetOutput(stderr)
	sub := &globals{}
	sub.register(fs)
	var (
		downloadFlag    bool
		uploadFlag      bool
		durationFlag    time.Duration
		connectionsFlag int
		singleFlag      bool
		publicInfoFlag  bool
		noSaveFlag      bool
		showSensitive   bool
	)
	fs.BoolVar(&downloadFlag, "download", true, "执行下载测速（--download=false 关闭）")
	fs.BoolVar(&uploadFlag, "upload", false, "执行上传测速（默认关闭）")
	fs.DurationVar(&durationFlag, "duration", 0, "稳态测量时长（覆盖配置，默认 10s）")
	fs.IntVar(&connectionsFlag, "connections", 0, "并行连接数（覆盖配置，默认 4）")
	fs.BoolVar(&singleFlag, "single", true, "下载时执行单连接对比（--single=false 关闭）")
	fs.BoolVar(&publicInfoFlag, "public-info", false, "开启公网出口 IP/ASN 查询（默认关闭）")
	fs.BoolVar(&noSaveFlag, "no-save", false, "不保存历史报告")
	fs.BoolVar(&showSensitive, "show-sensitive", false, "输出未脱敏报告（显示 MAC/公网 IP）")
	fs.Usage = func() { printCheckUsage(fs.Output()) }

	if containsHelp(args) {
		fs.SetOutput(stdout)
		fs.Usage()
		return ExitOK
	}
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "check 不接受位置参数: %s\n", strings.Join(fs.Args(), " "))
		return ExitUsage
	}
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
	g := mergeGlobals(root, *sub)
	if g.timeout < 0 {
		fmt.Fprintln(stderr, "参数错误: --timeout 不能为负数")
		return ExitUsage
	}
	cfg, err := config.Load(g.configPath)
	if err != nil {
		fmt.Fprintf(stderr, "加载配置失败: %v\n", err)
		return ExitError
	}
	if set["duration"] {
		cfg.Speed.Duration = config.Duration(durationFlag)
	}
	if set["connections"] {
		cfg.Speed.Connections = connectionsFlag
	}
	if set["single"] {
		cfg.Speed.SingleConnectionCompare = singleFlag
	}
	upload := cfg.Speed.UploadEnabled
	if set["upload"] {
		upload = uploadFlag
	}
	if err := cfg.Validate(); err != nil {
		fmt.Fprintf(stderr, "配置校验失败: %v\n", err)
		return ExitError
	}

	diagOpts := buildDiagnoseOptions(cfg, false)
	if set["public-info"] {
		diagOpts.PublicInfo.Enabled = publicInfoFlag
	}
	speedOpts := buildSpeedOptions(cfg, downloadFlag, upload)
	checkOpts := check.Options{
		Diagnose:    diagOpts,
		Speed:       speedOpts,
		Thresholds:  buildThresholds(cfg),
		ToolVersion: version.Version,
	}
	color := !g.noColor && getenv("NO_COLOR") == "" && isTerminal(stdout)
	progressColor := !g.noColor && getenv("NO_COLOR") == "" && isTerminal(stderr)
	if !g.json {
		checkOpts.Progress = func(ev check.ProgressEvent) {
			renderProgress(stderr, speed.ProgressEvent{Phase: ev.Stage, Status: ev.Status, Message: ev.Message}, progressColor)
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if g.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, g.timeout)
		defer cancel()
	}

	rep, runErr := check.Run(ctx, checkOpts)
	if rep != nil {
		outRep := rep
		if showSensitive {
			outRep = report.Unmasked(rep)
		} else {
			outRep = report.Mask(rep)
		}
		if g.json {
			if err := writeJSON(stdout, outRep); err != nil {
				fmt.Fprintf(stderr, "输出失败: %v\n", err)
				return ExitError
			}
		} else {
			renderCheck(stdout, outRep, color)
		}
		if cfg.Check.SaveHistory && !noSaveFlag {
			if st, err := storeFromConfig(cfg); err != nil {
				fmt.Fprintf(stderr, "警告: 无法打开历史存储: %v\n", err)
			} else if err := st.Save(rep); err != nil {
				fmt.Fprintf(stderr, "警告: 保存历史报告失败: %v\n", err)
			} else if !g.json {
				fmt.Fprintf(stderr, "历史已保存: %s/%s.json\n", st.Dir(), rep.ID)
			}
		}
	}
	if runErr != nil {
		if errors.Is(runErr, context.Canceled) {
			fmt.Fprintln(stderr, "体检已取消")
			return ExitCancelled
		}
		if errors.Is(runErr, context.DeadlineExceeded) {
			fmt.Fprintf(stderr, "体检超时（--timeout %s）\n", g.timeout)
			return ExitError
		}
		fmt.Fprintf(stderr, "错误: %v\n", runErr)
		return ExitError
	}
	if rep != nil && len(rep.Failures) > 0 {
		if !g.json {
			fmt.Fprintln(stderr, "体检存在失败项，详见报告中的失败信息。")
		}
		return ExitError
	}
	return ExitOK
}

func cmdReport(args []string, root globals, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("report", flag.ContinueOnError)
	fs.SetOutput(stderr)
	sub := &globals{}
	sub.register(fs)
	var (
		formatFlag    string
		outputPath    string
		idFlag        string
		inputPath     string
		showSensitive bool
	)
	fs.StringVar(&formatFlag, "format", "md", "导出格式：json | md | html")
	fs.StringVar(&outputPath, "o", "", "输出文件路径（为空输出到 stdout）")
	fs.StringVar(&idFlag, "id", "", "指定历史报告 ID（默认最新）")
	fs.StringVar(&inputPath, "input", "", "从指定 JSON 报告文件读取（优先于 --id）")
	fs.BoolVar(&showSensitive, "show-sensitive", false, "显示敏感信息（默认脱敏 MAC/公网 IP）")
	fs.Usage = func() { printReportUsage(fs.Output()) }
	if containsHelp(args) {
		fs.SetOutput(stdout)
		fs.Usage()
		return ExitOK
	}
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "report 不接受位置参数: %s\n", strings.Join(fs.Args(), " "))
		return ExitUsage
	}
	g := mergeGlobals(root, *sub)
	cfg, err := config.Load(g.configPath)
	if err != nil {
		fmt.Fprintf(stderr, "加载配置失败: %v\n", err)
		return ExitError
	}
	var rep *report.Report
	if inputPath != "" {
		data, err := os.ReadFile(inputPath)
		if err != nil {
			fmt.Fprintf(stderr, "读取报告文件失败: %v\n", err)
			return ExitError
		}
		var parsed report.Report
		if err := json.Unmarshal(data, &parsed); err != nil {
			fmt.Fprintf(stderr, "解析报告文件失败: %v\n", err)
			return ExitError
		}
		rep = &parsed
	} else {
		st, err := storeFromConfig(cfg)
		if err != nil {
			fmt.Fprintf(stderr, "打开历史存储失败: %v\n", err)
			return ExitError
		}
		if idFlag != "" {
			rep, err = st.Get(idFlag)
			if err != nil {
				fmt.Fprintf(stderr, "读取历史报告失败: %v\n", err)
				return ExitError
			}
		} else {
			list, err := st.List()
			if err != nil {
				fmt.Fprintf(stderr, "读取历史列表失败: %v\n", err)
				return ExitError
			}
			if len(list) == 0 {
				fmt.Fprintln(stderr, "没有历史体检报告，请先运行 net-doctor check")
				return ExitError
			}
			rep, err = st.Get(list[0].ID)
			if err != nil {
				fmt.Fprintf(stderr, "读取最新历史报告失败: %v\n", err)
				return ExitError
			}
		}
	}
	if showSensitive {
		rep = report.Unmasked(rep)
	} else {
		rep = report.Mask(rep)
	}
	data, err := report.Render(formatFlag, rep)
	if err != nil {
		fmt.Fprintf(stderr, "导出报告失败: %v\n", err)
		return ExitError
	}
	if outputPath != "" && outputPath != "-" {
		if err := os.WriteFile(outputPath, data, 0o644); err != nil {
			fmt.Fprintf(stderr, "写入报告失败: %v\n", err)
			return ExitError
		}
		fmt.Fprintf(stdout, "报告已导出: %s（格式 %s，报告 ID %s）\n", outputPath, formatFlag, rep.ID)
		return ExitOK
	}
	if _, err := stdout.Write(data); err != nil {
		fmt.Fprintf(stderr, "输出报告失败: %v\n", err)
		return ExitError
	}
	return ExitOK
}

func buildDiagnoseOptions(cfg *config.Config, includeBufferbloat bool) diagnose.Options {
	d := cfg.Diagnose
	resolvers := make([]diagnose.ResolverOption, 0, len(d.DNS.PublicResolvers))
	for _, r := range d.DNS.PublicResolvers {
		resolvers = append(resolvers, diagnose.ResolverOption{Name: r.Name, Address: r.Address, Region: r.Region})
	}
	return diagnose.Options{
		DNS: diagnose.DNSOptions{
			Timeout:         d.DNS.Timeout.Std(),
			SlowThreshold:   d.DNS.SlowThreshold.Std(),
			DomesticDomains: append([]string(nil), d.DNS.Domains.Domestic...),
			ForeignDomains:  append([]string(nil), d.DNS.Domains.Foreign...),
			Resolvers:       resolvers,
		},
		Proxy: diagnose.ProxyOptions{
			CommonPorts:      append([]int(nil), d.Proxy.CommonPorts...),
			PortProbeTimeout: d.Proxy.PortProbeTimeout.Std(),
			DetectProcesses:  d.Proxy.DetectProcesses,
		},
		Connections: diagnose.ConnectionsOptions{
			WarnThreshold:     d.Connections.WarnThreshold,
			CriticalThreshold: d.Connections.CriticalThreshold,
			TopN:              d.Connections.TopN,
		},
		Route: diagnose.RouteOptions{
			MaxHops:        d.Route.TracerouteMaxHops,
			Timeout:        d.Route.TracerouteTimeout.Std(),
			HopLatencyWarn: d.Route.HopLatencyWarn.Std(),
			Target:         d.Route.Target,
		},
		Bufferbloat: diagnose.BufferbloatOptions{
			IdleProbes:      d.Bufferbloat.IdleProbes,
			LoadProbes:      d.Bufferbloat.LoadProbes,
			LoadDuration:    d.Bufferbloat.LoadDuration.Std(),
			Connections:     d.Bufferbloat.Connections,
			ModerateDeltaMs: d.Bufferbloat.ModerateDeltaMs,
			SevereDeltaMs:   d.Bufferbloat.SevereDeltaMs,
			ChunkBytes:      cfg.Speed.ChunkSize,
			ProbeTimeout:    d.DNS.Timeout.Std(),
			UseEnvProxy:     cfg.Speed.UseEnvProxy,
		},
		PublicInfo: diagnose.PublicInfoOptions{
			Enabled: d.PublicInfo.Enabled,
			URL:     d.PublicInfo.URL,
		},
		WiFi: diagnose.WiFiThresholds{
			WeakSignalDBm: d.WiFi.WeakSignalDBm,
			FairSignalDBm: d.WiFi.FairSignalDBm,
		},
		Wired: diagnose.WiredThresholds{
			SlowLinkMbps: d.Wired.SlowLinkMbps,
		},
		Nodes:              mapNodes(cfg.Speed.Nodes),
		IncludeBufferbloat: includeBufferbloat,
	}
}

func cmdDiagnose(args []string, root globals, stdout, stderr io.Writer, getenv func(string) string) int {
	fs := flag.NewFlagSet("diagnose", flag.ContinueOnError)
	fs.SetOutput(stderr)
	sub := &globals{}
	sub.register(fs)
	var publicInfoFlag bool
	fs.BoolVar(&publicInfoFlag, "public-info", false, "开启公网出口 IP/ASN 查询（默认关闭，报告默认脱敏）")
	fs.Usage = func() { printDiagnoseUsage(fs.Output()) }

	if containsHelp(args) {
		fs.SetOutput(stdout)
		fs.Usage()
		return ExitOK
	}
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "diagnose 不接受位置参数: %s\n", strings.Join(fs.Args(), " "))
		return ExitUsage
	}
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
	g := mergeGlobals(root, *sub)
	if g.timeout < 0 {
		fmt.Fprintln(stderr, "参数错误: --timeout 不能为负数")
		return ExitUsage
	}
	cfg, err := config.Load(g.configPath)
	if err != nil {
		fmt.Fprintf(stderr, "加载配置失败: %v\n", err)
		return ExitError
	}
	opts := buildDiagnoseOptions(cfg, true)
	if set["public-info"] {
		opts.PublicInfo.Enabled = publicInfoFlag
	}
	color := !g.noColor && getenv("NO_COLOR") == "" && isTerminal(stdout)
	progressColor := !g.noColor && getenv("NO_COLOR") == "" && isTerminal(stderr)
	if !g.json {
		opts.Progress = func(ev diagnose.Progress) {
			renderProgress(stderr, speed.ProgressEvent{Phase: ev.Stage, Status: ev.Status, Message: ev.Message}, progressColor)
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if g.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, g.timeout)
		defer cancel()
	}
	res := diagnose.Run(ctx, opts)
	if g.json {
		if err := writeJSON(stdout, res); err != nil {
			fmt.Fprintf(stderr, "输出失败: %v\n", err)
			return ExitError
		}
	} else {
		renderDiagnose(stdout, res, color)
	}
	if ctx.Err() != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			fmt.Fprintln(stderr, "诊断已取消")
			return ExitCancelled
		}
		fmt.Fprintf(stderr, "诊断超时（--timeout %s）\n", g.timeout)
		return ExitError
	}
	return ExitOK
}

func cmdServe(args []string, root globals, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	sub := &globals{}
	sub.register(fs)
	var (
		portFlag   int
		hostFlag   string
		noOpenFlag bool
	)
	fs.IntVar(&portFlag, "port", 0, "监听端口（默认取配置，默认 7788）")
	fs.StringVar(&hostFlag, "host", "", "监听地址（默认取配置，默认 127.0.0.1）")
	fs.BoolVar(&noOpenFlag, "no-open", false, "不自动打开浏览器")
	fs.Usage = func() { printServeUsage(fs.Output()) }
	if containsHelp(args) {
		fs.SetOutput(stdout)
		fs.Usage()
		return ExitOK
	}
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "serve 不接受位置参数: %s\n", strings.Join(fs.Args(), " "))
		return ExitUsage
	}
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
	g := mergeGlobals(root, *sub)
	cfg, err := config.Load(g.configPath)
	if err != nil {
		fmt.Fprintf(stderr, "加载配置失败: %v\n", err)
		return ExitError
	}
	if set["port"] {
		cfg.Web.Port = portFlag
	}
	if set["host"] {
		cfg.Web.Host = hostFlag
	}
	if err := cfg.Validate(); err != nil {
		fmt.Fprintf(stderr, "配置校验失败: %v\n", err)
		return ExitError
	}
	st, err := storeFromConfig(cfg)
	if err != nil {
		fmt.Fprintf(stderr, "打开历史存储失败: %v\n", err)
		return ExitError
	}
	srv, err := webui.New(webui.Options{Config: cfg, Store: st})
	if err != nil {
		fmt.Fprintf(stderr, "初始化 Web 服务失败: %v\n", err)
		return ExitError
	}
	addr := net.JoinHostPort(cfg.Web.Host, strconv.Itoa(cfg.Web.Port))
	displayHost := cfg.Web.Host
	if displayHost == "0.0.0.0" || displayHost == "::" {
		displayHost = "127.0.0.1"
	}
	url := "http://" + net.JoinHostPort(displayHost, strconv.Itoa(cfg.Web.Port))
	fmt.Fprintf(stdout, "NetDoctor Web 已启动: %s\n", url)
	fmt.Fprintln(stdout, "提示: 本工具只做只读诊断，不会修改任何系统网络设置。按 Ctrl-C 停止。")
	if !noOpenFlag {
		go openBrowser(url)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if g.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, g.timeout)
		defer cancel()
	}
	if err := srv.Run(ctx, addr); err != nil {
		fmt.Fprintf(stderr, "Web 服务运行失败: %v\n", err)
		return ExitError
	}
	if ctx.Err() != nil && !errors.Is(ctx.Err(), context.Canceled) {
		fmt.Fprintf(stderr, "Web 服务超时停止（--timeout %s）\n", g.timeout)
		return ExitError
	}
	return ExitOK
}

func openBrowser(url string) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.CommandContext(ctx, "open", url)
	case "windows":
		cmd = exec.CommandContext(ctx, "rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.CommandContext(ctx, "xdg-open", url)
	}
	_ = cmd.Start()
	_ = cmd.Wait()
}

func cmdServer(args []string, root globals, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("server", flag.ContinueOnError)
	fs.SetOutput(stderr)
	sub := &globals{}
	sub.register(fs)
	var (
		portFlag int
		hostFlag string
	)
	fs.IntVar(&portFlag, "port", 0, "监听端口（默认取配置，默认 7789）")
	fs.StringVar(&hostFlag, "host", "", "监听地址（默认取配置，默认 0.0.0.0）")
	fs.Usage = func() { printServerUsage(fs.Output()) }
	if containsHelp(args) {
		fs.SetOutput(stdout)
		fs.Usage()
		return ExitOK
	}
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "server 不接受位置参数: %s\n", strings.Join(fs.Args(), " "))
		return ExitUsage
	}
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
	g := mergeGlobals(root, *sub)
	cfg, err := config.Load(g.configPath)
	if err != nil {
		fmt.Fprintf(stderr, "加载配置失败: %v\n", err)
		return ExitError
	}
	if set["port"] {
		cfg.Server.Port = portFlag
	}
	if set["host"] {
		cfg.Server.Host = hostFlag
	}
	if err := cfg.Validate(); err != nil {
		fmt.Fprintf(stderr, "配置校验失败: %v\n", err)
		return ExitError
	}
	addr := net.JoinHostPort(cfg.Server.Host, strconv.Itoa(cfg.Server.Port))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if g.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, g.timeout)
		defer cancel()
	}

	displayHost := cfg.Server.Host
	if displayHost == "0.0.0.0" || displayHost == "::" {
		displayHost = "127.0.0.1"
	}
	baseURL := "http://" + net.JoinHostPort(displayHost, strconv.Itoa(cfg.Server.Port))
	if g.json {
		_ = writeJSON(stdout, map[string]any{
			"status":       "listening",
			"listen":       addr,
			"latency_url":  baseURL + "/latency",
			"download_url": baseURL + "/download?bytes={bytes}",
			"upload_url":   baseURL + "/upload",
		})
	} else {
		fmt.Fprintf(stdout, "NetDoctor 自建测速节点已启动，监听 %s\n", addr)
		fmt.Fprintf(stdout, "  latency_url:  %s/latency\n", baseURL)
		fmt.Fprintf(stdout, "  download_url: %s/download?bytes={bytes}\n", baseURL)
		fmt.Fprintf(stdout, "  upload_url:   %s/upload\n", baseURL)
		fmt.Fprintln(stdout, "按 Ctrl-C 停止。")
	}
	srv := server.New(server.Options{})
	if err := srv.Run(ctx, addr); err != nil {
		fmt.Fprintf(stderr, "测速服务端运行失败: %v\n", err)
		return ExitError
	}
	if ctx.Err() != nil && !errors.Is(ctx.Err(), context.Canceled) {
		fmt.Fprintf(stderr, "测速服务端超时停止（--timeout %s）\n", g.timeout)
		return ExitError
	}
	return ExitOK
}

func cmdVersion(args []string, root globals, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("version", flag.ContinueOnError)
	fs.SetOutput(stderr)
	sub := &globals{}
	sub.register(fs)
	fs.Usage = func() { printVersionUsage(fs.Output()) }
	if containsHelp(args) {
		fs.SetOutput(stdout)
		fs.Usage()
		return ExitOK
	}
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "version 不接受位置参数: %s\n", strings.Join(fs.Args(), " "))
		return ExitUsage
	}
	g := mergeGlobals(root, *sub)

	if g.json {
		info := struct {
			Version   string `json:"version"`
			Commit    string `json:"commit"`
			BuildDate string `json:"build_date"`
			GoVersion string `json:"go_version"`
			OS        string `json:"os"`
			Arch      string `json:"arch"`
		}{
			Version:   version.Version,
			Commit:    version.Commit,
			BuildDate: version.Date,
			GoVersion: runtime.Version(),
			OS:        runtime.GOOS,
			Arch:      runtime.GOARCH,
		}
		if err := writeJSON(stdout, info); err != nil {
			fmt.Fprintf(stderr, "输出失败: %v\n", err)
			return ExitError
		}
		return ExitOK
	}
	fmt.Fprintln(stdout, version.String())
	return ExitOK
}

func cmdSpeed(args []string, root globals, stdout, stderr io.Writer, getenv func(string) string) int {
	fs := flag.NewFlagSet("speed", flag.ContinueOnError)
	fs.SetOutput(stderr)
	sub := &globals{}
	sub.register(fs)

	var (
		downloadFlag    bool
		uploadFlag      bool
		durationFlag    time.Duration
		connectionsFlag int
		singleFlag      bool
	)
	fs.BoolVar(&downloadFlag, "download", true, "执行下载测速（--download=false 关闭）")
	fs.BoolVar(&uploadFlag, "upload", false, "执行上传测速（默认关闭，需显式开启）")
	fs.DurationVar(&durationFlag, "duration", 0, "稳态测量时长（覆盖配置文件，默认 10s）")
	fs.IntVar(&connectionsFlag, "connections", 0, "并行连接数（覆盖配置文件，默认 4）")
	fs.BoolVar(&singleFlag, "single", true, "下载时执行单连接对比（--single=false 关闭）")
	fs.Usage = func() { printSpeedUsage(fs.Output()) }

	if containsHelp(args) {
		fs.SetOutput(stdout)
		fs.Usage()
		return ExitOK
	}
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "speed 不接受位置参数: %s\n", strings.Join(fs.Args(), " "))
		fs.Usage()
		return ExitUsage
	}
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })

	g := mergeGlobals(root, *sub)
	if g.timeout < 0 {
		fmt.Fprintln(stderr, "参数错误: --timeout 不能为负数")
		return ExitUsage
	}

	cfg, err := config.Load(g.configPath)
	if err != nil {
		fmt.Fprintf(stderr, "加载配置失败: %v\n", err)
		return ExitError
	}
	if set["duration"] {
		cfg.Speed.Duration = config.Duration(durationFlag)
	}
	if set["connections"] {
		cfg.Speed.Connections = connectionsFlag
	}
	if set["single"] {
		cfg.Speed.SingleConnectionCompare = singleFlag
	}
	upload := cfg.Speed.UploadEnabled
	if set["upload"] {
		upload = uploadFlag
	}
	if err := cfg.Validate(); err != nil {
		fmt.Fprintf(stderr, "配置校验失败: %v\n", err)
		return ExitError
	}

	color := !g.noColor && getenv("NO_COLOR") == "" && isTerminal(stdout)
	progressColor := !g.noColor && getenv("NO_COLOR") == "" && isTerminal(stderr)

	opts := speed.Options{
		Duration:          cfg.Speed.Duration.Std(),
		Warmup:            cfg.Speed.Warmup.Std(),
		Connections:       cfg.Speed.Connections,
		SingleCompare:     cfg.Speed.SingleConnectionCompare,
		Download:          downloadFlag,
		Upload:            upload,
		ChunkBytes:        cfg.Speed.ChunkSize,
		UploadChunkBytes:  cfg.Speed.UploadChunkSize,
		SampleInterval:    cfg.Speed.SampleInterval.Std(),
		NodeSelectTimeout: cfg.Speed.NodeSelectTimeout.Std(),
		UseEnvProxy:       cfg.Speed.UseEnvProxy,
		Nodes:             mapNodes(cfg.Speed.Nodes),
		Latency: speed.LatencyOptions{
			Count:                  cfg.Speed.Latency.Count,
			Interval:               cfg.Speed.Latency.Interval.Std(),
			Timeout:                cfg.Speed.Latency.Timeout.Std(),
			MaxConsecutiveFailures: cfg.Speed.Latency.MaxConsecutiveFailures,
			IncludeGateway:         cfg.Speed.Latency.IncludeGateway,
			CustomTargets:          mapCustomTargets(cfg.Speed.Latency.CustomTargets),
		},
		ToolVersion: version.Version,
		UserAgent:   version.UserAgent(),
	}
	if !g.json {
		opts.Progress = func(ev speed.ProgressEvent) {
			renderProgress(stderr, ev, progressColor)
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if g.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, g.timeout)
		defer cancel()
	}

	res, runErr := speed.Run(ctx, opts)

	hasData := res != nil && (res.Latency != nil || res.Download != nil || res.Upload != nil)
	if res != nil && g.json {
		if err := writeJSON(stdout, res); err != nil {
			fmt.Fprintf(stderr, "输出失败: %v\n", err)
			return ExitError
		}
	} else if hasData {
		renderSpeed(stdout, res, color)
	}

	if runErr != nil {
		if errors.Is(runErr, context.Canceled) {
			fmt.Fprintln(stderr, "测速已取消")
			return ExitCancelled
		}
		if errors.Is(runErr, context.DeadlineExceeded) {
			fmt.Fprintf(stderr, "测速超时（--timeout %s）: %v\n", g.timeout, runErr)
			return ExitError
		}
		fmt.Fprintf(stderr, "错误: %v\n", runErr)
		return ExitError
	}
	if res != nil && len(res.Failures) > 0 {
		if !g.json {
			fmt.Fprintln(stderr, "测速存在失败项，详见上方“失败”部分。")
		}
		return ExitError
	}
	return ExitOK
}

func mapNodes(nodes []config.NodeConfig) []speed.Node {
	out := make([]speed.Node, 0, len(nodes))
	for _, n := range nodes {
		out = append(out, speed.Node{
			Name:        n.Name,
			LatencyURL:  n.LatencyURL,
			DownloadURL: n.DownloadURL,
			UploadURL:   n.UploadURL,
		})
	}
	return out
}

func mapCustomTargets(targets []config.CustomTarget) []speed.CustomTarget {
	out := make([]speed.CustomTarget, 0, len(targets))
	for _, t := range targets {
		out = append(out, speed.CustomTarget{Name: t.Name, URL: t.URL})
	}
	return out
}

func isHelpArg(arg string) bool {
	return arg == "-h" || arg == "--help" || arg == "-help"
}

func containsHelp(args []string) bool {
	for _, a := range args {
		if isHelpArg(a) {
			return true
		}
	}
	return false
}

func printRootUsage(w io.Writer) {
	fmt.Fprint(w, `NetDoctor — 跨平台网络诊断工具（只诊断、不自动修复）

用法:
  net-doctor <command> [flags]

命令:
  check     一键体检：诊断 + 测速 + Bufferbloat + 推断 + 评分 + 保存历史
  speed     测速：延迟/抖动/丢包、下载（多连接 + 单连接对比）、上传
  diagnose  诊断：本机连接、DNS、代理/VPN、连接数、路由、Bufferbloat
  report    导出报告：JSON / Markdown / HTML
  serve     启动本地 Web 界面（默认端口 7788）
  server    启动自建测速节点（默认端口 7789）
  version   显示版本信息
  help      显示帮助

全局参数:
  --json            以 JSON 输出结果
  --no-color        禁用彩色输出
  --timeout <dur>   整体超时（如 60s；0 表示不限制）
  --config <path>   指定 YAML 配置文件

示例:
  net-doctor speed
  net-doctor speed --download --upload --duration 10s --connections 4
  net-doctor speed --json > result.json

提示: NetDoctor 不会修改任何系统网络设置；所有数值均为真实测量，失败会明确报错。
后续里程碑将提供 check / diagnose / report / serve / server 命令。
`)
}

func printVersionUsage(w io.Writer) {
	fmt.Fprint(w, `用法:
  net-doctor version [--json]

显示 NetDoctor 版本、提交、构建时间与运行环境。
`)
}

func printCheckUsage(w io.Writer) {
	fmt.Fprint(w, `用法:
  net-doctor check [flags]

一键体检：连通性 → DNS → 代理 → 延迟/丢包 → 下载 → 上传 → Bufferbloat → 推断，
输出总分、分项得分、结论与可执行建议，并默认保存到本地历史（无云端上传）。
只读诊断，不会修改任何系统网络设置；MAC 与公网 IP 默认脱敏。

参数:
  --download            执行下载测速（默认 true，--download=false 关闭）
  --upload              执行上传测速（默认关闭）
  --duration <dur>      稳态测量时长（覆盖配置，默认 10s）
  --connections <n>     并行连接数（覆盖配置，默认 4）
  --single              下载时执行单连接对比（默认 true，--single=false 关闭）
  --public-info         开启公网出口 IP/ASN 查询（默认关闭）
  --no-save             不保存历史报告
  --show-sensitive      输出未脱敏报告（显示 MAC/公网 IP）
  --json                以 JSON 输出报告
  --no-color            禁用彩色输出
  --timeout <dur>       整体超时（如 120s；0 表示不限制）
  --config <path>       指定 YAML 配置文件
`)
}

func printReportUsage(w io.Writer) {
	fmt.Fprint(w, `用法:
  net-doctor report [flags]

从本地历史报告（默认最新）或 --input JSON 文件导出报告。
默认脱敏 MAC 与公网 IP；使用 --show-sensitive 可显示原始信息。

参数:
  --format <fmt>        导出格式：json | md | html（默认 md）
  -o <path>             输出文件路径（为空或 "-" 输出到 stdout）
  --id <id>             指定历史报告 ID（默认最新）
  --input <path>        从指定 JSON 报告文件读取
  --show-sensitive      显示敏感信息（MAC/公网 IP）
  --config <path>       指定 YAML 配置文件
`)
}

func printDiagnoseUsage(w io.Writer) {
	fmt.Fprint(w, `用法:
  net-doctor diagnose [flags]

只读诊断：本机连接与链路、Wi-Fi 信号、DNS 对比、代理/VPN、TCP 连接数、路由/Traceroute、Bufferbloat。
不会修改任何系统网络设置；失败项会说明原因，不输出模拟数据。

参数:
  --public-info     开启公网出口 IP/ASN 查询（默认关闭，报告中默认脱敏）
  --json            以 JSON 输出结果
  --no-color        禁用彩色输出
  --timeout <dur>   整体超时（如 60s；0 表示不限制）
  --config <path>   指定 YAML 配置文件
`)
}

func printServeUsage(w io.Writer) {
	fmt.Fprint(w, `用法:
  net-doctor serve [--port 7788]

启动本地 Web 界面（嵌入 Vue3 前端）：首页一键体检、SSE 分阶段进度与取消、结果页、历史对比、设置页。
默认仅监听 127.0.0.1；无遥测、无云端上传；只读诊断，不修改系统网络设置。

参数:
  --port <n>        监听端口（默认取配置，默认 7788）
  --host <addr>     监听地址（默认取配置，默认 127.0.0.1）
  --no-open         不自动打开浏览器
  --timeout <dur>   运行超时（0 表示不限制）
  --config <path>   指定 YAML 配置文件
`)
}

func printServerUsage(w io.Writer) {
	fmt.Fprint(w, `用法:
  net-doctor server [--port 7789] [--host 0.0.0.0]

启动 NetDoctor 自建测速节点，提供延迟/下载/上传端点，供 speed --config 指向本节点做局域网/自托管精确测试。
端点: GET /latency、GET /download?bytes=N、POST /upload、GET /healthz

参数:
  --port <n>        监听端口（默认取配置，默认 7789）
  --host <addr>     监听地址（默认取配置，默认 0.0.0.0）
  --json            以 JSON 输出启动信息
  --timeout <dur>   运行超时（0 表示不限制）
  --config <path>   指定 YAML 配置文件
`)
}

func printSpeedUsage(w io.Writer) {
	fmt.Fprint(w, `用法:
  net-doctor speed [flags]

测速：延迟/抖动/丢包（网关、公共节点、自定义目标）+ 下载（多连接与单连接对比）+ 上传（默认关闭）。
结果注明测试节点、时间与连接数；节点不可用时自动切换备选并告知。

参数:
  --download            执行下载测速（默认 true，--download=false 关闭）
  --upload              执行上传测速（默认关闭；配置 upload_enabled: true 时默认开启）
  --duration <dur>      稳态测量时长（覆盖配置，默认 10s；预热 1s 丢弃）
  --connections <n>     并行连接数（覆盖配置，默认 4，范围 1–64）
  --single              下载时执行单连接对比（默认 true，--single=false 关闭）
  --json                以 JSON 输出结果
  --no-color            禁用彩色输出
  --timeout <dur>       整体超时（如 60s；0 表示不限制）
  --config <path>       指定 YAML 配置文件

说明:
  - 测速只读，不会修改任何系统网络设置。
  - 上传测速会流式发送随机数据，默认关闭，需显式使用 --upload。
  - 默认遵循 HTTP_PROXY / HTTPS_PROXY 环境变量，检测到代理时会在结果中提示。
`)
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

func isTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}
