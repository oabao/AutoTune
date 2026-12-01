package model

import "testing"

// TestProgramRegistryDefaults 验证程序注册实体的默认值与表名（持久化契约）。
func TestProgramRegistryDefaults(t *testing.T) {
	row := NewProgramRegistry("svc-a", "订单服务")
	if row.ID != "svc-a" || row.Name != "订单服务" {
		t.Fatalf("基础字段错误: %+v", row)
	}
	if row.Status != "READY" {
		t.Fatalf("默认状态应为 READY，实际 %q", row.Status)
	}
	if row.Builtin {
		t.Fatalf("默认不应为内置程序")
	}
	if row.Minimize == nil {
		t.Fatalf("Minimize 应初始化为空切片（避免 JSONB null）")
	}
	if row.ContextConfig == nil {
		t.Fatalf("ContextConfig 应初始化为空 map（避免 JSONB null）")
	}
	if row.CreatedAt.IsZero() || row.UpdatedAt.IsZero() {
		t.Fatalf("时间戳应初始化: created=%v updated=%v", row.CreatedAt, row.UpdatedAt)
	}
	if got := (ProgramRegistry{}).TableName(); got != "program_registry" {
		t.Fatalf("表名应为 program_registry，实际 %q", got)
	}
}
