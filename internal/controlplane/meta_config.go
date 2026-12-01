package controlplane

import (
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	"rsi-platform/internal/timeparse"
)

// Meta 自动进化调度的默认配置值。
const (
	// defaultMetaEnabled 默认关闭：定时执行会周期性消耗 LLM 配额，
	// 必须由运维显式设置 RSI_META_ENABLED=true 开启，保证「不改变默认行为」。
	defaultMetaEnabled = false
	// defaultMetaInterval 默认执行间隔（一天一轮）。
	defaultMetaInterval = 24 * time.Hour
	// defaultMetaMinHistory 默认最少历史任务数（样本不足不优化，避免无意义消耗）。
	defaultMetaMinHistory = 5
)

// MetaSchedulerConfig 调度配置。
type MetaSchedulerConfig struct {
	// Enabled 是否启用定时自动执行。
	Enabled bool
	// Interval 执行间隔（必须为正时长）。
	Interval time.Duration
	// MinHistory 历史任务少于此数时跳过本轮，避免样本不足就优化策略。
	MinHistory int
}

// MetaSchedulerConfigFromEnv 从环境变量读取调度配置，非法值回退默认并记日志。
//
// 环境变量：
//   - RSI_META_ENABLED：true/false，默认 false（关闭）。
//   - RSI_META_INTERVAL：如 "30m" / "6h" / "2d" / "24h"，默认 24h；复用 timeparse 统一语法。
//   - RSI_META_MIN_HISTORY：非负整数，默认 5。
//
// 任何非法值都不会让进程启动失败：回退默认值并打印告警，保证健壮性。
func MetaSchedulerConfigFromEnv() MetaSchedulerConfig {
	cfg := MetaSchedulerConfig{
		Enabled:    defaultMetaEnabled,
		Interval:   defaultMetaInterval,
		MinHistory: defaultMetaMinHistory,
	}

	// RSI_META_ENABLED：布尔开关，非法回退 false。
	if raw := strings.TrimSpace(os.Getenv("RSI_META_ENABLED")); raw != "" {
		if enabled, err := strconv.ParseBool(raw); err != nil {
			log.Printf("警告：RSI_META_ENABLED=%q 非法，回退默认 %v: %v", raw, defaultMetaEnabled, err)
		} else {
			cfg.Enabled = enabled
		}
	}

	// RSI_META_INTERVAL：时长，非法/非正回退 24h。
	if d, err := timeparse.Parse(os.Getenv("RSI_META_INTERVAL"), defaultMetaInterval); err != nil {
		log.Printf("警告：RSI_META_INTERVAL=%q 非法，回退默认 %s: %v", os.Getenv("RSI_META_INTERVAL"), defaultMetaInterval, err)
		cfg.Interval = defaultMetaInterval
	} else if d <= 0 {
		// 间隔必须为正，否则 time.NewTicker 会 panic。
		log.Printf("警告：RSI_META_INTERVAL=%q 必须为正时长，回退默认 %s", os.Getenv("RSI_META_INTERVAL"), defaultMetaInterval)
		cfg.Interval = defaultMetaInterval
	} else {
		cfg.Interval = d
	}

	// RSI_META_MIN_HISTORY：非负整数，非法回退 5。
	if raw := strings.TrimSpace(os.Getenv("RSI_META_MIN_HISTORY")); raw != "" {
		if n, err := strconv.Atoi(raw); err != nil || n < 0 {
			log.Printf("警告：RSI_META_MIN_HISTORY=%q 非法（须为非负整数），回退默认 %d", raw, defaultMetaMinHistory)
		} else {
			cfg.MinHistory = n
		}
	}

	return cfg
}
