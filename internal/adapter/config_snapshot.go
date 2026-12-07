package adapter

// 本文件收口「应用配置前读一次原值快照」的两个共用动作（N42）：
//
//	① 有限重试：把「瞬时抖动」与「真的读不到」分开处理；
//	② 判断「本次要改的键，快照里到底有没有可信的原值」。
//
// # 为什么必须收口（真实缺陷 N42）
//
// Pulsar / StarRocks 的 ApplyConfiguration 都是同一套结构：**先读当前配置当回滚目标，
// 再逐项下发**。而「读」那一步的错误被丢弃：
//
//	var current map[string]string
//	_ = a.getJSON("/admin/v2/brokers/configuration/values", &current)   // 错误丢了
//	...
//	a.lastApplied[key] = current[key]                                  // 读失败时是 ""
//
// 于是 lastApplied 里记的「实验前原值」实际是空串。回滚时 POST
// `/configuration/{key}/{空值}`，把参数设成空串 —— 那不是恢复，是破坏。
// N41 的回滚核验能如实报 FAILED_ENV_DIRTY，但那时环境已经被改坏了；
// 根因是**没有可信的回滚目标就开始实验**。
//
// # 判据
//
// 拿不到可信原值，就不要改这个键 —— 且必须是「一个键拿不到 ⇒ 整次 apply 都不执行」，
// 而不是「跳过这个键、其余照改」：后者会把候选悄悄削成一个**没人提出过**的配置，
// 报告上还看不出来（指标有数、候选有名字，只是少了两个参数）。
//
// # 为什么不用推断兜底
//
// 不猜「这个参数大概是什么默认值」，也不在快照读不到时换一个数据源去凑原值：
// 回滚目标和核验读回必须是**同一条通道的同一个读数**，否则核验就变成对着另一个
// 目标核对（那是自证）。

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// ReadConfigSnapshot 读一次「实验前原值快照」，失败时按 attempts/backoff 有限重试。
//
// 为什么要有重试：读配置失败常常只是瞬时抖动（连接被 reset、Admin API 正在重启、
// MySQL 连接被回收）。一次失败就判「无法建立回滚目标」会让本来能跑的实验跑不起来，
// 而这是本改动唯一的真实反作用。重试必须是**有限**的：抖动与真故障最终必须收敛到
// 同一个结论 —— 要么拿到可信原值，要么如实失败。
//
// attempts <= 0 或 read == nil 时按「一次、不重试」处理，避免调用方传零值导致空转。
// 第 i 次重试前等待 backoff*i（i 从 1 起），即 1×backoff、2×backoff…递增，
// 让相邻两次请求不落在同一个瞬时故障窗口里。
func ReadConfigSnapshot(attempts int, backoff time.Duration, read func() (map[string]string, error)) (map[string]string, error) {
	if read == nil {
		return nil, fmt.Errorf("读配置快照的回调为空")
	}
	if attempts <= 0 {
		attempts = 1
	}
	var lastErr error
	for i := 0; i < attempts; i++ {
		if i > 0 && backoff > 0 {
			time.Sleep(backoff * time.Duration(i))
		}
		snap, err := read()
		if err == nil {
			return snap, nil
		}
		lastErr = err
	}
	return nil, lastErr
}

// MissingSnapshotKeys 返回 keys 中「快照里根本没有这一项」的键（字典序，便于稳定文案）。
//
// 用 comma-ok 而不是 `snapshot[k] == ""`：参数的原值**合法地**可能就是空串
// （Pulsar 的某些字符串型配置默认就是 ""）。那是可信原值，与「快照里没有这一项」
// 是两件事 —— 后者意味着我们根本不知道它原来是什么（参数名拼错、该参数不允许
// 动态变更、读回结果不完整），也就没有回滚目标。
func MissingSnapshotKeys(keys []string, snapshot map[string]string) []string {
	missing := make([]string, 0, len(keys))
	for _, k := range keys {
		if _, ok := snapshot[k]; !ok {
			missing = append(missing, k)
		}
	}
	sort.Strings(missing)
	return missing
}

// ConfigSnapshotUnavailableReason 组装「原值快照读不到」的统一失败文案。
//
// 两个适配器必须说同一句话：用户在报告里看到的应当是「同一类问题」，
// 而不是每个适配器一套措辞（那样看起来像两个不同的缺陷）。
func ConfigSnapshotUnavailableReason(source string, attempts int, err error) string {
	if attempts < 1 {
		attempts = 1
	}
	detail := "无重试"
	if attempts > 1 {
		detail = fmt.Sprintf("重试 %d 次仍失败", attempts)
	}
	return fmt.Sprintf("读取 %s 失败（%s）：%v；没有可信的回滚目标，故未应用任何变更（集群未改动）",
		source, detail, err)
}

// ConfigSnapshotMissingReason 组装「要改的键在原值快照里没有」的统一失败文案。
//
// 与「读不到」分开措辞：读不到是基础设施问题（重试/查连通性），
// 而这里是**读成功但没有这个参数**，多半是参数名拼错或该参数不允许动态变更。
// 两者的处置完全不同，文案不能说成同一句。
func ConfigSnapshotMissingReason(source string, missing []string) string {
	return fmt.Sprintf("以下参数在 %s 里读不到当前值（可能是参数名拼错、该参数不允许动态变更，或读回结果不完整）：%s；"+
		"没有可信的回滚目标，故未应用任何变更（集群未改动）",
		source, strings.Join(missing, ", "))
}

// ConfigParamReconcileReason 组装「参数对账不通过」的统一失败文案（N45-d）。
//
// 与 ConfigSnapshotMissingReason 的关系：后者是**不可判**时（读数不带全貌）仍在使用
// 的原文，一个字都不改；本函数是**判得出来**之后的话术 —— 逐键说清「为什么不能改」，
// 因为此时我们已经知道原因（不存在 / 不可动态变更 / 不在可变集内），
// 再让读者去猜就是浪费已经拿到的证据。
//
// 两个领域适配器共用本函数（与 ConfigSnapshot*Reason 同一约定）：同一类问题
// 在两个适配器里必须听起来是同一类问题。
func ConfigParamReconcileReason(rep ParamReconcileReport) string {
	// 逐键明细里已经写明「在哪个读数里、为什么」，所以这里不再重复来源：
	// 同一句话里点名两次同一个读数会让读者以为有两处证据。
	if detail := rep.Details(); detail != "" {
		return "参数对账未通过：" + detail + "；本次未应用任何变更（集群未改动）"
	}
	return "参数对账未通过；本次未应用任何变更（集群未改动）"
}

// SortedConfigKeys 返回候选配置的键（字典序）。
//
// 用于让「读快照 / 校验 / 下发 / 文案」四处遍历顺序确定：map 遍历顺序随机，
// 而错误文案要能被日志比对、失败时下发的键序应当可复现。
func SortedConfigKeys(cfg map[string]interface{}) []string {
	keys := make([]string, 0, len(cfg))
	for k := range cfg {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
