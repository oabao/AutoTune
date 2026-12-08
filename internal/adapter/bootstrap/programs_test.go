package bootstrap

import (
	"testing"

	"rsi-platform/internal/adapter"
)

// TestEveryDomainAdapterDeclaresProgram 断言「每个领域 Adapter 都有程序声明」。
//
// 没有它，新增一个 domain Adapter 时最容易漏的就是 Programs() 里那一行 ——
// 症状是「适配器注册成功、能力清单都对，但程序列表里没有它」，属于静默缺失。
//
// 消费点：Programs() 与 Instances() 的一致性；两个生产者都是本包。
func TestEveryDomainAdapterDeclaresProgram(t *testing.T) {
	declared := map[string]bool{}
	for _, d := range Programs() {
		if d.DomainAdapter == "" {
			t.Fatalf("Programs() 里 %s 未声明 DomainAdapter", d.ID)
		}
		declared[d.DomainAdapter] = true
	}
	for _, m := range Builtins().List() {
		if m == nil || m.Type != adapter.AdapterTypeDomain {
			continue
		}
		if !declared[m.AdapterID] {
			t.Errorf("领域 Adapter %s 没有对应的内置程序声明（补 bootstrap.Programs）", m.AdapterID)
		}
	}
}
