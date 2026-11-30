package controlplane

// 本文件是外部插件注册/上传的纯 DTO 与错误哨兵（P2）。
// 铁律：controlplane 不 import remote 机制包，注册编排由 composition root（main.go）接线。

// RegisterAdapterRequest 是 POST /api/v1/adapters 的请求体。
type RegisterAdapterRequest struct {
	AdapterID   string `json:"adapter_id" binding:"required"`
	ArtifactURI string `json:"artifact_uri" binding:"required"`
}

// UploadResult 是 POST /api/v1/adapters/upload 的返回体。
type UploadResult struct {
	ArtifactURI string `json:"artifact_uri"`
	SHA256      string `json:"sha256"`
	SizeBytes   int64  `json:"size_bytes"`
}
