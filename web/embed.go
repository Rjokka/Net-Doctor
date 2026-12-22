// Package web 嵌入前端构建产物（web/dist），供 net-doctor serve 使用。
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var distFS embed.FS

// FS 返回前端静态资源文件系统（根目录为 dist 内容）。
func FS() fs.FS {
	sub, err := fs.Sub(distFS, "dist")
	if err != nil {
		return distFS
	}
	return sub
}
