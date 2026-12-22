// Package version 保存构建版本信息，可通过 -ldflags 在构建时覆盖。
package version

import (
	"fmt"
	"runtime"
)

var (
	// Version 是语义化版本号。
	Version = "0.1.0-dev"
	// Commit 是构建对应的 git 提交（短哈希）。
	Commit = "none"
	// Date 是构建时间。
	Date = "unknown"
)

// UserAgent 返回测速请求使用的 User-Agent。
func UserAgent() string {
	return "NetDoctor/" + Version
}

// String 返回人类可读的版本信息。
func String() string {
	return fmt.Sprintf("NetDoctor %s (commit %s, built %s, %s/%s, %s)",
		Version, Commit, Date, runtime.GOOS, runtime.GOARCH, runtime.Version())
}
