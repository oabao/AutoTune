package controlplane

import (
	"reflect"
	"strings"
	"testing"
)

// 本文件守「声明依赖不会让契约哈希漂移」（P1-3 §3.3 的兼容性主张）。
//
// # 为什么用反射而不做「改前改后算两次 hash」的行为测试
//
// v1/v2 的哈希输入结构里根本没有 `adapter.Manifest` 字段 —— 也就是说
// `Manifest.Dependencies` 结构上**不可能**参与哈希，行为测试会恒绿（空转）。
// 真正会坏掉的是**将来**：某天有人为了「让缓存区分依赖声明」把 Manifest
// （或整份声明）塞进 ContractHashInput，那一刻缓存与回放会集体失效，
// 而没有任何测试会红。
//
// 所以这里断言的是「哈希输入里不许出现 Manifest / Dependencies」这件事本身。

// TestContractHashInputsExcludeManifest 断言两套契约哈希输入都不含声明载体。
func TestContractHashInputsExcludeManifest(t *testing.T) {
	inputs := []struct {
		name string
		v    any
	}{
		{"ContractHashInput(v1)", ContractHashInput{}},
		{"ContractHashInputV2(v2)", ContractHashInputV2{}},
	}
	for _, in := range inputs {
		t.Run(in.name, func(t *testing.T) {
			var bad []string
			for _, name := range fieldTypeNames(reflect.TypeOf(in.v)) {
				lower := strings.ToLower(name)
				if strings.Contains(lower, "manifest") || strings.Contains(lower, "dependencies") {
					bad = append(bad, name)
				}
			}
			if len(bad) > 0 {
				t.Fatalf("%s 里出现了声明载体字段 %v：声明一次依赖就会让契约哈希变化，"+
					"缓存与回放立即失效（见 p13 决策文档 §3.3）", in.name, bad)
			}
		})
	}
}

// fieldTypeNames 递归收集结构体字段的类型名（含嵌套结构体，限两层）。
//
// 限两层是刻意的：哈希输入里声明载体若出现，只会作为直接字段或
// 一级嵌套出现；无限递归会在带自引用的类型上转圈。
func fieldTypeNames(t reflect.Type) []string {
	if t == nil {
		return nil
	}
	if t.Kind() == reflect.Ptr {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return nil
	}
	names := make([]string, 0, t.NumField())
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		names = append(names, f.Name, f.Type.String())
		if f.Type.Kind() == reflect.Struct {
			names = append(names, fieldTypeNames(f.Type)...)
		}
	}
	return names
}
