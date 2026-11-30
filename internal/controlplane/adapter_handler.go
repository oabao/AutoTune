package controlplane

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"rsi-platform/internal/adapter"
)

// GetAdapterHandler 返回 GET /api/v1/adapters/:id 的 handler。
// 复用 AdapterService.Get 读取单个 Adapter 详情；不存在返回 404。
// 独立成函数以便在 controlplane 包内做 HTTP 级测试（不依赖 main.go 的完整启动流程）。
func GetAdapterHandler(svc *AdapterService) gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.Param("id")
		if id == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "缺少 adapter id"})
			return
		}
		info, err := svc.Get(id)
		if err != nil {
			if errors.Is(err, adapter.ErrAdapterNotFound) {
				c.JSON(http.StatusNotFound, gin.H{"error": "未知 Adapter: " + id})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, info)
	}
}
