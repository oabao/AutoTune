package starrocks

// 本文件抽象 FE 侧的两个外部动作：读回全部参数（Snapshot）与写单个参数（Set）。
//
// # 为什么要有这个注入缝（N42）
//
// `admin show frontend config` 与 `admin set frontend config` 都要 MySQL 协议，
// 单测没有 FE 集群。而 N42 的判据「拿不到可信原值就不改」恰恰发生在**写之前**：
// 如果「读原值」这一步不能被替换，那么「读失败 ⇒ 一项都不改」这条语义就只能
// 靠读代码相信 —— 而这正是前几轮反复出错的地方。
//
// 设计取向与 verifyFEValues（核验读回）一致：只替换**外部动作**，
// 判断逻辑（哪些键缺原值、要不要失败、快照记什么）仍是被测对象本体。
//
// # 为什么回滚的 FE 写入也走这里
//
// 「实验前原值」与「回滚写回」必须是同一条通道，否则核验对的就不是回滚实际
// 用过的那条路径（另一个真相来源）。生产实现（mysqlFEConsole）零行为变化，
// 只是把原来内联在 ApplyConfiguration / RollbackConfig 里的 SQL 挪进来。

import (
	"errors"
	"fmt"

	"github.com/go-sql-driver/mysql"

	"rsi-platform/internal/adapter"
)

// feConsole 是 FE 参数的读写通道。
type feConsole interface {
	// Snapshot 读回 FE 全部参数（key → 当前值）。
	//
	// 返回 error 表示「这一次读不到」：调用方必须把它当作「不知道原值是什么」，
	// 绝不能退化成「原值是空串」。
	Snapshot() (map[string]string, error)
	// Set 执行 `admin set frontend config ("key" = "value")`。
	Set(key, value string) error
}

// feParamEntry 是 FE 参数的一项**全貌**：当前值 + 实验前是不是静态参数。
type feParamEntry struct {
	Value string
	// Static 来自 `admin show frontend config` 的 IsMutable 列（Static = !IsMutable）。
	//
	// ★ 它的**唯一**合法用途是出「实验前是静态参数」的告警，**绝不参与「能不能改」的
	// 判定**（设计 §1.3 / §7-8）。真机实测：IsMutable=false 的参数 `admin set` 照样成功，
	// 值真的变了，连 IsMutable 都被翻成 true ⇒ 那是**状态**不是**能力**。
	// 用状态判能力会把「其实改得动」的合法候选静默拒掉。
	Static bool
}

// feParamCatalog 是 FE 通道的**可选**能力：一次读取拿到全貌（含可变性）。
//
// # 为什么是可选接口，而不是把 Snapshot 的签名改掉
//
// Snapshot 返回 map[string]string，IsMutable 在这一步被压掉（N45-d 之前的事实）。
// 改签名会波及全部注入缝与既有测试；而这些测试绝大多数只关心「值」。
// 用可选接口表达「这个通道的读数带不带全貌」，正好对应判定力的真实来源：
//
//	实现 Catalog() ⇒ 读数带全貌 ⇒ 三判（可变 / 不可变 / 不存在）
//	未实现        ⇒ 读数不带全貌 ⇒ Observed=false ⇒ 回到今天（SNAPSHOT_KEY_MISSING）
//
// 「缺证据」的后果是**回到今天**，不是换一个结论 —— 这是本设计的核心防线，
// 所以它必须由一个能力位表达，而不是靠猜读数里的字段。
type feParamCatalog interface {
	Catalog() (map[string]feParamEntry, error)
}

// 生产实现必须带全貌：掉队就编译不过，而不是悄悄退回「不可判」。
var _ feParamCatalog = mysqlFEConsole{}

// mysqlFEConsole 是 feConsole 的生产实现：经 MySQL 协议操作 FE。
type mysqlFEConsole struct {
	a *Adapter
}

// Catalog 一次读回 FE 全部参数的全貌（key → 当前值 + 是否可动态变更）。
//
// 与 Snapshot 跑**同一条 SQL**（`admin show frontend config`），区别只是不再丢弃
// IsMutable 列 —— 不新增任何外部读。
func (c mysqlFEConsole) Catalog() (map[string]feParamEntry, error) {
	db, err := c.a.connect()
	if err != nil {
		return nil, fmt.Errorf("连接 FE 失败: %w", err)
	}
	cfgs, err := queryFrontendConfig(db)
	if err != nil {
		return nil, fmt.Errorf("读取 FE 配置失败: %w", err)
	}
	out := make(map[string]feParamEntry, len(cfgs))
	for _, cfg := range cfgs {
		out[cfg.Key] = feParamEntry{Value: cfg.Value, Static: !cfg.IsMutable}
	}
	return out, nil
}

// Snapshot 通过 `admin show frontend config` 读回全部 FE 参数。
func (c mysqlFEConsole) Snapshot() (map[string]string, error) {
	db, err := c.a.connect()
	if err != nil {
		return nil, fmt.Errorf("连接 FE 失败: %w", err)
	}
	cfgs, err := queryFrontendConfig(db)
	if err != nil {
		return nil, fmt.Errorf("读取 FE 配置失败: %w", err)
	}
	out := make(map[string]string, len(cfgs))
	for _, cfg := range cfgs {
		out[cfg.Key] = cfg.Value
	}
	return out, nil
}

// Set 执行一条 `admin set frontend config`。
//
// 值用 %s 拼接（与历史实现一致）：FE 的这条 SQL 只接受字面量，
// 且 StarRocks 侧会自行规范化数值形态（"60" → "60.0"），核验已允许数值等价。
func (c mysqlFEConsole) Set(key, value string) error {
	db, err := c.a.connect()
	if err != nil {
		// 连不上 ⇒ 环境，不是「值被拒」：不给码。
		return fmt.Errorf("连接 FE 失败: %w", err)
	}
	stmt := fmt.Sprintf("admin set frontend config (\"%s\" = \"%s\")", key, value)
	if _, err := db.Exec(stmt); err != nil {
		return feSetFailure(key, err)
	}
	return nil
}

// feSetFailure 把 `admin set frontend config` 的失败分成两类（结构化判据，不读文案）。
//
//	FE 回了**服务端错误包**（*mysql.MySQLError）⇒ 目标收到了这条 set 并拒绝了取值
//	                                          ⇒ adapter.TargetRejection（N45-g 下游）
//	连接层错误（driver.ErrBadConn / net 错误）⇒ 环境，无码（处置是可重试，不是换候选）
//
// 抽成独立函数是为了能在没有 FE 集群的情况下测试这条判别：注入一个
// *mysql.MySQLError 就能验「服务端错误包 ⇒ 有码」，注入 driver.ErrBadConn 就能验
// 「连接错误 ⇒ 无码」。若把判别留在 Set 里，这两个方向都只能靠真集群验证。
//
// 文案**一字不改**（仍是「设置 <key> 失败: <原文>」）：码是净增信息，不重写人读文案。
//
// ★ 本处（而非调用方 mysqlFEConsole.Set）是 `adapter.TargetRejection` 的产生点之一。
// P1a 把 internal/adapter/target_rejection.go 的原「三个产生点」对照表按下发通道分类，
// 具体位置迁到产生方自己：原表写的是 `mysqlFEConsole.Set`，实测构造点在它调用的
// 本函数里，迁移时按实测位置记录（顺手修掉了那处指错）。
func feSetFailure(key string, err error) error {
	msg := fmt.Sprintf("设置 %s 失败: %v", key, err)
	var serverErr *mysql.MySQLError
	if errors.As(err, &serverErr) {
		return adapter.NewTargetRejection(key, int(serverErr.Number), msg, err)
	}
	return fmt.Errorf("设置 %s 失败: %w", key, err)
}

// feConsoleOrDefault 返回生效的 FE 通道：注入了用注入的，否则用生产实现。
//
// 生产实现按需构造（只持有 *Adapter），不缓存：Adapter 的连接是惰性建立的，
// 缓存一个 console 并不会省下什么，却会多一个可能与 a.db 不同步的状态。
func (a *Adapter) feConsoleOrDefault() feConsole {
	a.mu.Lock()
	console := a.feAPI
	a.mu.Unlock()
	if console != nil {
		return console
	}
	return mysqlFEConsole{a: a}
}

// feReading 是 FE 一次读取的结果：值快照 + （可选）全貌。
type feReading struct {
	// snapshot 是 key → 当前值（N42 的回滚目标）。
	snapshot map[string]string
	// catalog 是 key → 全貌；nil 表示这个通道的读数**不带**全貌（不可判可变性）。
	catalog map[string]feParamEntry
}

// readFEParams 一次读取 FE 参数。
//
// ★ 只读一次：通道实现 Catalog() 时用 Catalog（一条 SQL 同时拿到值与可变性），
// 否则退回 Snapshot。**两份读数**会让「回滚目标」与「对账证据」来自不同的两次读，
// 而 N42 的规矩是「回滚目标与核验读回必须同一条通道的同一个读数」。
func readFEParams(console feConsole) (feReading, error) {
	if catalogConsole, ok := console.(feParamCatalog); ok {
		catalog, err := catalogConsole.Catalog()
		if err != nil {
			return feReading{}, err
		}
		snapshot := make(map[string]string, len(catalog))
		for key, entry := range catalog {
			snapshot[key] = entry.Value
		}
		return feReading{snapshot: snapshot, catalog: catalog}, nil
	}
	snapshot, err := console.Snapshot()
	if err != nil {
		return feReading{}, err
	}
	return feReading{snapshot: snapshot}, nil
}

// fePresence 把 FE 全貌映射成对账证据的逐键状态。
//
// 只产出两种状态：在读数里（PresencePresent）/ 不在（PresenceAbsent）。
// **刻意不产出 PresenceMutable 或「不可变更」**：那需要拿 IsMutable 判能力，
// 而真机证明那是把状态当能力（§1.3）。能不能改，交给下发的真实结果。
//
// catalog 为 nil（读数不带全貌）时返回 nil：证据层面就是「不知道」，
// 由 ParamEvidence.Observed=false 表达，**不许**在这里编一个 PresenceAbsent。
func fePresence(keys []string, catalog map[string]feParamEntry) map[string]adapter.Presence {
	if catalog == nil {
		return nil
	}
	out := make(map[string]adapter.Presence, len(keys))
	for _, key := range keys {
		if _, ok := catalog[key]; ok {
			out[key] = adapter.PresencePresent
			continue
		}
		out[key] = adapter.PresenceAbsent
	}
	return out
}

// staticKeys 返回 keys 里「实验前是静态参数」的那些（只用于出告警）。
//
// 独立成函数是为了让「IsMutable 只出现在这里」这件事可审计：它一旦出现在
// fePresence / judgeFEParams 的判定分支里，就说明能力/状态又被混用了。
func staticKeys(keys []string, catalog map[string]feParamEntry) []string {
	if catalog == nil {
		return nil
	}
	out := make([]string, 0, len(keys))
	for _, key := range keys {
		if entry, ok := catalog[key]; ok && entry.Static {
			out = append(out, key)
		}
	}
	return out
}
