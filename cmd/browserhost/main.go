// browserhost 是 nativeMessaging host 可执行入口。
// 只做 stdio ↔ 桌面 socket 的帧转发，不解析页面内容、不读取 Cookie。
package main

import (
	"context"
	"log"
	"os"

	"mygo-seo/internal/browser"
)

func main() {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	desktop, err := browser.DialDesktop(ctx)
	if err != nil {
		log.Printf("浏览器桥 host 无法连接桌面应用: %v", err)
		os.Exit(1)
	}
	if err := browser.HostLoop(ctx, desktop, os.Stdin, os.Stdout); err != nil {
		log.Printf("浏览器桥 host 转发失败: %v", err)
		os.Exit(1)
	}
}
