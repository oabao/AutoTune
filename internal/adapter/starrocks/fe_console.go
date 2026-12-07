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

// mysqlFEConsole 是 feConsole 的生产实现：经 MySQL 协议操作 FE。
type mysqlFEConsole struct {
	a *Adapter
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
