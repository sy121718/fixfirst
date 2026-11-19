// seoapp 是 MyGo SEO 的兼容 CLI 入口；命令实现位于 internal/cli。
package main

import (
	"os"

	"mygo-seo/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr))
}
