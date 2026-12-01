package main

import (
	"log"

	"rsi-platform/internal/artifact"
	"rsi-platform/internal/controlplane"
	"rsi-platform/internal/worker"
)

// hydrateRuntime 启动时从 DB 依次重建三包内存态（composition root 接线助手）。
//
// 每个包的 Hydrate 失败仅告警并降级为内存空态/降级态，绝不 panic、绝不阻断 router.Run。
// worker 的 Hydrate 内含 MarkWorkersOffline 语义（把 DB 中非 OFFLINE 统一置 OFFLINE 再加载）。
func hydrateRuntime(knowledgeSvc *controlplane.KnowledgeService, artifactManager *artifact.Manager, workerManager *worker.Manager) {
	if err := knowledgeSvc.Hydrate(); err != nil {
		log.Printf("知识库 Hydrate 失败，降级内存态: %v", err)
	}
	if err := artifactManager.Hydrate(); err != nil {
		log.Printf("产物索引 Hydrate 失败，降级内存态: %v", err)
	}
	if err := workerManager.Hydrate(); err != nil {
		log.Printf("Worker 名单 Hydrate 失败，降级内存态: %v", err)
	}
}
