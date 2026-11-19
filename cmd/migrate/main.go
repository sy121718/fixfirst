// migrate 在独立迁移连接上执行版本化 SQL 迁移。
package main

import (
	"context"
	"log"
	"os"

	"mygo-seo/internal/store"
)

func main() {
	dsn := os.Getenv("MYGO_SEO_DSN")
	if dsn == "" {
		log.Fatal("MYGO_SEO_DSN 未设置")
	}
	if err := store.Migrate(context.Background(), dsn); err != nil {
		log.Fatalf("迁移失败: %v", err)
	}
	log.Println("数据库迁移完成")
}
