package adapter

import (
	"encoding/json"
	"testing"
)

// 本文件守 `Manifest.Dependencies`（P1-3 T02：依赖对账的**期望侧**载体）。
//
// 三条会被下游直接依赖的性质：
//  1. 空 = 未声明，且**不出现在 JSON 里**（否则「未声明」与「声明了空清单」无法区分）；
//  2. 声明值原样保留、顺序不丢（两侧按 ID 逐字比对）；
//  3. 不参与任何契约哈希 —— 声明一次依赖不该让缓存/回放失效。

// TestManifestDependenciesOmitEmpty 钉住「未声明」不写进 JSON。
//
// 若空切片被序列化成 `"dependencies":[]`，读数据的人会以为
// 「这个 Adapter 声明过、确认没有依赖」—— 而实际是「没声明」。
// 这两者的门禁结论完全不同（② 判 NO_DEPENDENCIES，未声明也可以走 ③）。
func TestManifestDependenciesOmitEmpty(t *testing.T) {
	raw, err := json.Marshal(Manifest{AdapterID: "x"})
	if err != nil {
		t.Fatalf("序列化失败: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("反序列化失败: %v", err)
	}
	if _, ok := got["dependencies"]; ok {
		t.Fatalf("未声明时不该出现 dependencies 字段: %s", raw)
	}
}

// TestManifestDependenciesRoundTrip 钉住声明值原样保留。
//
// 逐字保留是硬要求：声明侧与观测侧比对的就是这些字符串，
// 任何「顺手规范化」（小写化、去连字符、排序去重）都会让比对失真。
func TestManifestDependenciesRoundTrip(t *testing.T) {
	want := []string{"svc-fe", "svc-be"}
	raw, err := json.Marshal(Manifest{AdapterID: "x", Dependencies: want})
	if err != nil {
		t.Fatalf("序列化失败: %v", err)
	}
	var back Manifest
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatalf("反序列化失败: %v", err)
	}
	if len(back.Dependencies) != len(want) {
		t.Fatalf("声明条数变了: %v", back.Dependencies)
	}
	for i := range want {
		if back.Dependencies[i] != want[i] {
			t.Fatalf("第 %d 条声明被改动: 期望 %q 实际 %q（顺序与字面值都必须原样保留）",
				i, want[i], back.Dependencies[i])
		}
	}
}
