// Package cli 实现 NetDoctor 的命令行入口、参数解析与输出渲染。
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/Rjokka/Net-Doctor/internal/config"
	"github.com/Rjokka/Net-Doctor/internal/speed"
	"github.com/Rjokka/Net-Doctor/internal/version"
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
	case "version":
		return cmdVersion(commandArgs, root, stdout, stderr)
	default:
		fmt.Fprintf(stderr, "未知命令: %s\n\n", command)
		printRootUsage(stderr)
		return ExitUsage
	}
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
  speed     测速：延迟/抖动/丢包、下载（多连接 + 单连接对比）、上传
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
