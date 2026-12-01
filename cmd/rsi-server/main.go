// rsi-server：RSI 平台控制面服务入口。
package main

import (
	"fmt"
	"log"

	"rsi-platform/internal/auth"
	"rsi-platform/internal/controlplane"
	"rsi-platform/internal/store"
)

func main() {
	db, err := store.Open(store.DefaultDSN)
	if err != nil {
		log.Fatalf("数据库连接失败: %v", err)
	}
	if err := store.Migrate(db); err != nil {
		log.Fatalf("数据库迁移失败: %v", err)
	}

	repo := store.NewRepository(db)
	svc := controlplane.NewService(repo)
	handler := controlplane.NewHandler(svc, repo)
	signer := auth.SignerFromEnv(auth.DefaultTTL)
	router := controlplane.SetupRouter(handler, repo, signer)

	addr := ":8080"
	fmt.Printf("rsi-server 启动于 %s\n", addr)
	if err := router.Run(addr); err != nil {
		log.Fatalf("服务启动失败: %v", err)
	}
}
