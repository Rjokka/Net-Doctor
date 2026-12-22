// NetDoctor 命令行入口。
package main

import (
	"os"

	"github.com/Rjokka/Net-Doctor/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr))
}
