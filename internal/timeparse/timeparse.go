// Package timeparse 提供「可配置超时」字符串的统一解析规则。
//
// 平台里有多处「一条命令/一轮迭代最多跑多久」的配置（构建超时 RSI_BUILD_TIMEOUT、
// coding agent 单次改码超时 RSI_CODING_AGENT_TIMEOUT …），它们的语法必须一致，
// 否则用户配了 `2d` 在一处生效、在另一处不生效。故把解析规则收敛到本包，
// 上层各自只提供自己的「默认值」（未配置时的兜底）。
//
// 支持的格式：
//   - 空串（未配置）→ 调用方默认值；
//   - "0" → 0，表示**不设上限**（由上层 ctx 取消 / 进程退出控制）；
//   - Go duration 语法："30m" / "2h" / "48h" / "7200s" / "1h30m"；
//   - 天语法："2d" / "1.5d"（= N × 24h，允许小数天）。
package timeparse

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Parse 解析超时配置字符串，未配置（空串）时返回 def。
//
// 语义约定（与 codingagent.ParseTimeout 历史行为完全一致）：
//   - 空串 → (def, nil)；
//   - "0" / "+0" / "-0" → (0, nil)，表示不设上限；
//   - 负数或非法语法 → (def, error)，调用方据此回退默认值并告警。
//
// def 允许 <= 0（调用方没有默认上限）：此时空串直接返回 def（通常是 0）。
func Parse(raw string, def time.Duration) (time.Duration, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return def, nil
	}
	if s == "0" || s == "+0" || s == "-0" {
		return 0, nil
	}
	if d, ok := parseDayDuration(s); ok {
		if d < 0 {
			return def, fmt.Errorf("超时不能为负数: %q", raw)
		}
		return d, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return def, fmt.Errorf("无法解析时长 %q: %w", raw, err)
	}
	if d < 0 {
		return def, fmt.Errorf("超时不能为负数: %q", raw)
	}
	return d, nil
}

// parseDayDuration 解析「Nd」天语法（N 可为小数）。非 d 后缀时返回 ok=false。
func parseDayDuration(s string) (time.Duration, bool) {
	if !strings.HasSuffix(s, "d") {
		return 0, false
	}
	num := strings.TrimSuffix(s, "d")
	if num == "" {
		return 0, false
	}
	days, err := strconv.ParseFloat(num, 64)
	if err != nil {
		return 0, false
	}
	return time.Duration(days * float64(24*time.Hour)), true
}
