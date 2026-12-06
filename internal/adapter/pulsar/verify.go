package pulsar

// 本文件实现回滚**核验**（N41，契约见 internal/adapter/rollback_verify.go）。
//
// # 为什么 Pulsar 必须能核验
//
// RollbackConfig 逐个 POST `/admin/v2/brokers/configuration/{key}/{value}`。
// 这条路径存在三种「报成功但没恢复」的形态：
//
//	· POST 返回 204 但 Broker 丢弃了更新（返回值正常、值没变）；
//	· 参数是 dynamic=false：更新即便被接受，也不会立刻反映到
//	  `/configuration/values`（下次重启才生效）；
//	· 回滚快照里的原值是空串 —— 应用前那次读配置失败，old 就成了空串，
//	  「恢复成空串」根本不是恢复。
//
// 因此核验必须**重新 GET** `/admin/v2/brokers/configuration/values` 读回来比对，
// 而不是相信那串 POST 的返回码。期望值来自 RollbackConfig 在清空 lastApplied 之前
// 交接的 rollbackExpect（「实验前读到的值」），不是刚 POST 进去的值。
//
// # 已知边界（如实记录）
//
//   - 只核验进了快照的参数（本次 apply 碰过的键）；其它参数不属于本次回滚的责任。
//   - dynamic=false 的参数无法核验「最终生效」：本核验只能给出**此刻**的事实，
//     失配时文案会明确写出 dynamic=false 而不是含糊地说「未恢复」。
//   - 声明为字符串的参数只认逐字相等（见 configValueEqual）。

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"rsi-platform/internal/adapter"
)

// 编译期断言：本适配器有外部状态（Broker 运行时配置），因此必须能被核验。
var _ adapter.RollbackVerifier = (*Adapter)(nil)

// brokerConfigEntry 是 GET /admin/v2/brokers/configuration 的单项结构（含 dynamic 标记）。
type brokerConfigEntry struct {
	Value   string `json:"value"`
	Dynamic *bool  `json:"dynamic"`
}

// VerifyRolledBack 重新读回 Broker 运行时配置，核对是否真的回到了实验前。
func (a *Adapter) VerifyRolledBack(_ context.Context) error {
	a.mu.Lock()
	pendingKeys := sortedKeys(a.lastApplied)
	expect := make(map[string]string, len(a.rollbackExpect))
	for k, v := range a.rollbackExpect {
		expect[k] = v
	}
	a.mu.Unlock()

	if len(pendingKeys) > 0 {
		// 快照非空 = 回滚没执行完。这一条独立成立，不必再去读 Broker。
		return fmt.Errorf("%d 个参数仍未回滚（回滚快照非空）: %s",
			len(pendingKeys), strings.Join(pendingKeys, ", "))
	}
	if len(expect) == 0 {
		// 从未应用过配置 ⇒ 无外部状态需要核对。
		return nil
	}

	var current map[string]string
	if err := a.getJSON("/admin/v2/brokers/configuration/values", &current); err != nil {
		// 读不回 = 无法核验。绝不能因为读不到就判通过。
		return fmt.Errorf("无法读回 Broker 配置核对回滚结果: %v", err)
	}

	// dynamic 标记只在出现失配时用于诊断文案；读不到不影响核验结论的方向
	//（失配仍然是失配，只是少了「可能未立即生效」这句解释）。
	var dynamic map[string]bool
	problems := make([]string, 0, len(expect))
	for _, key := range sortedKeys(expect) {
		want := expect[key]
		got, ok := current[key]
		if !ok {
			problems = append(problems, fmt.Sprintf("%s 无法核验（读回的 configuration/values 里没有该参数，期望 %q）", key, want))
			continue
		}
		if configValueEqual(want, got) {
			continue
		}
		if dynamic == nil {
			dynamic = a.dynamicFlags()
		}
		msg := fmt.Sprintf("%s 未恢复（期望 %q，实际 %q）", key, want, got)
		if isDynamic, known := dynamic[key]; known && !isDynamic {
			msg += "；该参数 dynamic=false，Broker 可能未立即应用更新（无法核验是否最终生效）"
		}
		problems = append(problems, msg)
	}

	if len(problems) > 0 {
		return fmt.Errorf("回滚后配置未恢复到实验前状态：%s", strings.Join(problems, "；"))
	}
	return nil
}

// dynamicFlags 读回参数是否可动态生效（仅用于失配时的诊断文案）。
//
// 读不到就返回 nil：诊断信息缺失不能让核验结论从「脏」变成「干净」，
// 也不能反过来把一次正常回滚判脏。
func (a *Adapter) dynamicFlags() map[string]bool {
	var raw map[string]brokerConfigEntry
	if err := a.getJSON("/admin/v2/brokers/configuration", &raw); err != nil {
		return nil
	}
	out := make(map[string]bool, len(raw))
	for k, e := range raw {
		if e.Dynamic != nil {
			out[k] = *e.Dynamic
		}
	}
	return out
}

// configValueEqual 判定「读回值」是否等于「实验前值」。
//
// 规则与 starrocks 的 configValueEqual 故意保持一致（两处独立实现，语义同一份）：
//
//	① 逐字相等 ⇒ 相等；
//	② 两侧都能解析为数字且数值相等 ⇒ 相等（"5000" vs "5000.0" 之类的形态差异）。
//
// 除此之外不做任何近似：字符串参数做大小写/空白归一、布尔做解释，
// 都会把「确实没恢复」粉饰成「已恢复」—— 那是假证据。
func configValueEqual(want, got string) bool {
	if want == got {
		return true
	}
	w, werr := strconv.ParseFloat(strings.TrimSpace(want), 64)
	g, gerr := strconv.ParseFloat(strings.TrimSpace(got), 64)
	return werr == nil && gerr == nil && w == g
}

// sortedKeys 返回 map[string]string 的字典序键（核验文案与遍历顺序必须稳定）。
func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
