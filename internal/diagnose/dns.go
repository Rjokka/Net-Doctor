package diagnose

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Rjokka/Net-Doctor/internal/sysinfo"
)

type lookupOutcome struct {
	ips   []string
	err   error
	durMs float64
	slow  bool
}

func runDNS(ctx context.Context, opts Options, netInfo sysinfo.NetworkInfo) (DNSResult, CheckResult) {
	t0 := time.Now()
	cfg := opts.DNS
	out := DNSResult{
		SystemServers: netInfo.DNS.Servers,
		Source:        netInfo.DNS.Source,
		Domains:       []DNSDomainResult{},
		Note:          "系统 DNS 与公共 DNS 解析同一批域名；CDN/地理调度可能导致 IP 不同，结果不一致仅供参考；慢阈值 " + cfg.SlowThreshold.String(),
	}

	type domainSpec struct {
		name     string
		category string
	}
	var specs []domainSpec
	for _, d := range cfg.DomesticDomains {
		specs = append(specs, domainSpec{name: d, category: "domestic"})
	}
	for _, d := range cfg.ForeignDomains {
		specs = append(specs, domainSpec{name: d, category: "foreign"})
	}
	check := CheckResult{
		ID:         "dns",
		Title:      "DNS 解析对比",
		Status:     "skip",
		Severity:   "info",
		Evidence:   []string{},
		Metrics:    map[string]any{"system_servers": netInfo.DNS.Servers, "source": netInfo.DNS.Source},
		DurationMs: 0,
	}
	if len(specs) == 0 {
		check.Evidence = []string{"未配置对比域名"}
		check.DurationMs = time.Since(t0).Milliseconds()
		return out, check
	}

	resolvers := cfg.Resolvers
	sysOutcomes := make([]lookupOutcome, len(specs))
	resOutcomes := make([][]lookupOutcome, len(specs))
	for i := range specs {
		resOutcomes[i] = make([]lookupOutcome, len(resolvers))
	}

	var wg sync.WaitGroup
	lookup := func(resolverAddr, domain string) lookupOutcome {
		qctx, cancel := context.WithTimeout(ctx, cfg.Timeout)
		defer cancel()
		start := time.Now()
		ips, err := opts.Provider.LookupHost(qctx, resolverAddr, domain)
		dur := time.Since(start)
		return lookupOutcome{
			ips:   ips,
			err:   err,
			durMs: round2(float64(dur.Microseconds()) / 1000.0),
			slow:  dur > cfg.SlowThreshold,
		}
	}

	for i := range specs {
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			sysOutcomes[i] = lookup("", specs[i].name)
		}()
		for j := range resolvers {
			j := j
			wg.Add(1)
			go func() {
				defer wg.Done()
				resOutcomes[i][j] = lookup(resolvers[j].Address, specs[i].name)
			}()
		}
	}
	wg.Wait()

	var systemDurSum float64
	var systemDurCount int
	var publicDurSum float64
	var publicDurCount int
	var evidence []string

	for i, spec := range specs {
		sysOut := sysOutcomes[i]
		domain := DNSDomainResult{
			Domain:           spec.name,
			Category:         spec.category,
			SystemIPs:        sysOut.ips,
			SystemDurationMs: sysOut.durMs,
			SystemSlow:       sysOut.slow,
			Resolvers:        make([]DNSResolverResult, 0, len(resolvers)),
		}
		if sysOut.err != nil {
			domain.SystemError = sysOut.err.Error()
			out.Failed++
		} else {
			systemDurSum += sysOut.durMs
			systemDurCount++
		}
		if sysOut.slow {
			out.Slow++
		}

		for j, r := range resolvers {
			ro := resOutcomes[i][j]
			rr := DNSResolverResult{
				Name:       r.Name,
				Address:    r.Address,
				Region:     r.Region,
				DurationMs: ro.durMs,
				IPs:        ro.ips,
				Slow:       ro.slow,
			}
			if ro.err != nil {
				rr.Error = ro.err.Error()
				domain.FailedResolvers++
				out.Failed++
			} else {
				publicDurSum += ro.durMs
				publicDurCount++
			}
			if ro.slow {
				domain.SlowResolvers++
				out.Slow++
			}
			if sysOut.err == nil && ro.err == nil && len(sysOut.ips) > 0 && len(ro.ips) > 0 && !ipsOverlap(sysOut.ips, ro.ips) {
				domain.Inconsistent = true
			}
			domain.Resolvers = append(domain.Resolvers, rr)
		}
		if domain.Inconsistent {
			out.Inconsistent++
		}
		out.Domains = append(out.Domains, domain)

		// 组装可读证据
		line := fmt.Sprintf("%s [%s]: 系统 %s", spec.name, spec.category, formatLookup(sysOut.ips, sysOut.err, sysOut.durMs))
		var parts []string
		for _, rr := range domain.Resolvers {
			parts = append(parts, fmt.Sprintf("%s %s", rr.Name, formatLookup(rr.IPs, errFromString(rr.Error), rr.DurationMs)))
		}
		line += "；" + strings.Join(parts, "；")
		if domain.Inconsistent {
			line += "（结果不一致）"
		}
		evidence = append(evidence, line)
	}

	if len(out.SystemServers) > 0 {
		check.Evidence = append(check.Evidence, fmt.Sprintf("系统 DNS 服务器: %s（来源: %s）", strings.Join(out.SystemServers, ", "), out.Source))
	} else {
		check.Evidence = append(check.Evidence, "未能读取系统 DNS 服务器配置")
	}
	check.Evidence = append(check.Evidence, evidence...)
	check.Evidence = append(check.Evidence, out.Note)

	if systemDurCount > 0 {
		check.Metrics["avg_system_ms"] = round2(systemDurSum / float64(systemDurCount))
	}
	if publicDurCount > 0 {
		check.Metrics["avg_public_ms"] = round2(publicDurSum / float64(publicDurCount))
	}
	check.Metrics["failed"] = out.Failed
	check.Metrics["slow"] = out.Slow
	check.Metrics["inconsistent"] = out.Inconsistent
	check.Metrics["domains"] = len(out.Domains)

	allQueries := len(specs) * (1 + len(resolvers))
	switch {
	case out.Failed >= allQueries && allQueries > 0:
		check.Status, check.Severity = "fail", "warn"
		check.Error = "所有 DNS 查询均失败（可能无网络或 DNS 被拦截）"
	case out.Failed > 0 || out.Slow > 0 || out.Inconsistent > 0:
		check.Status, check.Severity = "warn", "warn"
	default:
		check.Status, check.Severity = "ok", "info"
	}
	check.DurationMs = time.Since(t0).Milliseconds()
	return out, check
}

func formatLookup(ips []string, err error, durMs float64) string {
	if err != nil {
		return fmt.Sprintf("失败(%.0fms): %s", durMs, err.Error())
	}
	if len(ips) == 0 {
		return fmt.Sprintf("空结果(%.0fms)", durMs)
	}
	return fmt.Sprintf("%.0fms [%s]", durMs, strings.Join(ips, ","))
}

func errFromString(s string) error {
	if s == "" {
		return nil
	}
	return &simpleError{s}
}

type simpleError struct{ msg string }

func (e *simpleError) Error() string { return e.msg }

func ipsOverlap(a, b []string) bool {
	set := map[string]bool{}
	for _, ip := range a {
		set[ip] = true
	}
	for _, ip := range b {
		if set[ip] {
			return true
		}
	}
	return false
}

func round2(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*100) / 100
}

// 保持 sort 导入用于未来扩展；避免未使用。
var _ = sort.Strings
