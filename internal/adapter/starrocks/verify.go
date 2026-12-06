package starrocks

// 本文件实现回滚**核验**（N41，契约见 internal/adapter/rollback_verify.go）。
//
// # 为什么 StarRocks 必须能核验
//
// RollbackConfig 会把候选参数按作用域恢复：BE 走 HTTP /api/update_config，
// FE 走 `admin set frontend config`。两条路径都存在「报成功但没恢复」的形态：
//
//	· BE 接口返回 200 而值没变（只读参数、旧版本 BE、请求被中间层吞掉）；
//	· FE 的 SQL 成功，但写进去的值被 StarRocks 规范化（"60" → "60.0" 之类）；
//	· 回滚快照里的原值是空串 —— 应用前那次读当前配置失败，old 就成了空串，
//	  此时「恢复成空串」根本不是恢复。
//
// 因此核验必须**重新读一遍**（FE: `admin show frontend config`；BE: /varz），
// 与实验前读到的值逐个比对，而不是相信回滚调用的返回值。
//
// # 期望值从哪来（这是核验成立的前提）
//
// 来自 RollbackConfig 在清空 lastApplied **之前**交接给 rollbackExpect 的那份快照
// —— 它是「实验前从集群读到的值」，不是「刚 POST 进去的值」。
// 若把刚写进去的值当期望再比一次，那是自证，只能证明「写操作没报错」。
//
// # 已知边界（如实记录）
//
//   - 只核验**进了快照的参数**。其它参数（本次 apply 没碰过的）不在责任范围内，
//     报它会变成「别人的债」由这次实验承担。
//   - FE 读回依赖 MySQL 连接；连不上时返回「无法读回」错误而不是通过。
//   - 数值允许等价（见 configValueEqual 的注释）；字符串参数只认逐字相等。
//   - 不能证明「参数会在某个未来时刻被 StarRocks 异步改回去」：本核验是瞬时事实。

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"rsi-platform/internal/adapter"
)

// rollbackExpectation 是一次回滚的**核验基准**：实验前读到的原值 + 回滚时判定的作用域。
//
// scope 在回滚时固定下来，核验不再重新问 paramScope：
// 作用域是「回滚时怎么恢复的」这件事的一部分，事后再查一次缓存等于引入第二个真相来源。
type rollbackExpectation struct {
	old   string
	scope string
}

// 编译期断言：本适配器有外部状态（FE/BE 参数），因此必须能被核验。
var _ adapter.RollbackVerifier = (*Adapter)(nil)

// VerifyRolledBack 重新读回 FE/BE 参数，核对是否真的回到了实验前。
func (a *Adapter) VerifyRolledBack(_ context.Context) error {
	a.mu.Lock()
	pendingKeys := sortedStringKeys(a.lastApplied)
	expect := make(map[string]rollbackExpectation, len(a.rollbackExpect))
	for k, v := range a.rollbackExpect {
		expect[k] = v
	}
	beURL := a.rollbackBEURL
	feFn := a.verifyFEValues
	a.mu.Unlock()

	if len(pendingKeys) > 0 {
		// 快照非空 = 回滚没执行完。这一条独立成立，不必再读集群。
		return fmt.Errorf("%d 个参数仍未回滚（回滚快照非空）: %s",
			len(pendingKeys), strings.Join(pendingKeys, ", "))
	}
	if len(expect) == 0 {
		// 从未应用过配置（或本适配器实例没做过参数变更）⇒ 无外部状态需要核对。
		return nil
	}

	feKeys, beKeys := splitExpectByScope(expect)
	problems := make([]string, 0, len(expect))

	if len(feKeys) > 0 {
		actual, err := a.readFrontendValues(feFn)
		if err != nil {
			problems = append(problems, "无法读回 FE 配置核对回滚结果: "+err.Error())
		} else {
			for _, key := range feKeys {
				if p := compareConfigValue("FE", key, expect[key].old, actual); p != "" {
					problems = append(problems, p)
				}
			}
		}
	}

	if len(beKeys) > 0 {
		switch {
		case strings.TrimSpace(beURL) == "":
			problems = append(problems, "无法核验 BE 参数：回滚时未记录 BE 基地址")
		default:
			actual, err := fetchBEConfigsFrom(beURL)
			if err != nil {
				problems = append(problems, "无法读回 BE 配置核对回滚结果: "+err.Error())
				break
			}
			for _, key := range beKeys {
				if p := compareConfigValue("BE", key, expect[key].old, actual); p != "" {
					problems = append(problems, p)
				}
			}
		}
	}

	if len(problems) > 0 {
		return fmt.Errorf("回滚后配置未恢复到实验前状态：%s", strings.Join(problems, "；"))
	}
	return nil
}

// readFrontendValues 读回 FE 当前配置（key → value）。
//
// feFn 是测试注入缝：单测没有 FE 集群，用它替换「读回」这一动作；
// 生产路径（feFn == nil）走 connect() + queryFrontendConfig，与回滚时同一份数据源。
func (a *Adapter) readFrontendValues(feFn func() (map[string]string, error)) (map[string]string, error) {
	if feFn != nil {
		return feFn()
	}
	db, err := a.connect()
	if err != nil {
		return nil, fmt.Errorf("连接 FE 失败: %w", err)
	}
	cfgs, err := queryFrontendConfig(db)
	if err != nil {
		return nil, fmt.Errorf("读取 FE 配置失败: %w", err)
	}
	out := make(map[string]string, len(cfgs))
	for _, c := range cfgs {
		out[c.Key] = c.Value
	}
	return out, nil
}

// compareConfigValue 比对单个参数；一致返回空串，不一致/无法核验返回中文问题描述。
//
// 「读回的配置里没有该参数」单独成一种问题：读不到 ≠ 已恢复。
func compareConfigValue(scope, key, want string, actual map[string]string) string {
	got, ok := actual[key]
	if !ok {
		return fmt.Sprintf("%s 参数 %s 无法核验（读回的配置里没有该参数，期望 %q）", scope, key, want)
	}
	if configValueEqual(want, got) {
		return ""
	}
	return fmt.Sprintf("%s 参数 %s 未恢复（期望 %q，实际 %q）", scope, key, want, got)
}

// configValueEqual 判定「读回值」是否等于「实验前值」。
//
// 规则只有两条，刻意保守：
//
//	① 逐字相等 ⇒ 相等；
//	② 两侧都能解析为数字且数值相等 ⇒ 相等（StarRocks 读回时可能把 "60" 写成 "60.0"、
//	   "4" 写成 "04"，形态差异不代表值变了）。
//
// 除此之外**不做任何近似**：给字符串参数做大小写/空白归一，或对布尔值做解释，
// 都会把「确实没恢复」粉饰成「已恢复」—— 那是假证据。
func configValueEqual(want, got string) bool {
	if want == got {
		return true
	}
	w, werr := strconv.ParseFloat(strings.TrimSpace(want), 64)
	g, gerr := strconv.ParseFloat(strings.TrimSpace(got), 64)
	return werr == nil && gerr == nil && w == g
}

// splitExpectByScope 按作用域分组并各自排序（结果确定，便于比对日志）。
func splitExpectByScope(expect map[string]rollbackExpectation) (feKeys, beKeys []string) {
	for key, e := range expect {
		if e.scope == "be" {
			beKeys = append(beKeys, key)
			continue
		}
		feKeys = append(feKeys, key)
	}
	sort.Strings(feKeys)
	sort.Strings(beKeys)
	return feKeys, beKeys
}

// sortedStringKeys 返回 map[string]string 的字典序键。
func sortedStringKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
