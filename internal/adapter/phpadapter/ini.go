package phpadapter

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"rsi-platform/internal/adapter"
)

// 本文件负责「PHP 参数 → 进程参数」的翻译，是适配器最核心的价值点。
//
// 两条铁律：
//  1. 绝不改写全局 php.ini——那会污染同机其他进程、无法回滚，也不符合
//     「配置变更必须幂等可回滚」（D03 §3.3）的要求。所有 ini 覆盖项都通过
//     `-d key=value` 注入本次进程，进程退出即失效。
//  2. 需要完整自定义 ini 时用 `-c <file>` 只读引用调用方提供的 ini 文件。
//
// php-fpm 的 pool 并发参数无法用 `-d` 表达（它们是 pool 配置而非 ini 指令），
// 因此只在 serve_mode=fpm 时生成临时 pool 配置，同样不触碰系统配置。

// iniEntry 是一条 php.ini 覆盖项。
type iniEntry struct {
	Key   string
	Value string
}

// String 返回 `key=value` 形式（`php -d` 的取值形态）。
func (e iniEntry) String() string { return e.Key + "=" + e.Value }

// boolINI 把布尔值转为 PHP ini 接受的 1/0。
func boolINI(v bool) string {
	if v {
		return "1"
	}
	return "0"
}

// normalizeJIT 归一化 opcache.jit 取值。
//
// 只接受 off / tracing / function（PHP 8 的 JIT 模式）；"disable" 视同 off。
// 其它未知取值返回 false，表示「不注入」——宁可不设，也不要给 PHP 传一个
// 非法值导致进程启动失败。
func normalizeJIT(v string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case opcacheJITOff, "0", "disable", "disabled":
		return opcacheJITOff, true
	case "tracing", "1":
		return "tracing", true
	case "function", "2":
		return "function", true
	}
	return "", false
}

// normalizePM 归一化 php-fpm 的 pm 取值（空串表示未配置）。
func normalizePM(v string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "static":
		return "static", true
	case "dynamic":
		return "dynamic", true
	case "ondemand", "on-demand":
		return "ondemand", true
	}
	return "", false
}

// iniSettingsOf 从 ctx.Configuration 解析 ini 覆盖项。
//
// 顺序固定（OPcache → 内存/执行 → 路径缓存），保证「同一配置产出同一命令」，
// 便于实验复现与候选配置差异对比。未显式配置的参数一律不注入，
// 避免对普通 PHP 工程产生行为副作用。
func iniSettingsOf(ctx *adapter.Context) []iniEntry {
	var out []iniEntry

	// ---- 1. OPcache ----
	enable, enableSet := configBool(ctx, paramOpcacheEnable)
	enableCLI, enableCLISet := configBool(ctx, paramOpcacheEnableCLI)
	jit, jitOK := normalizeJIT(configString(ctx, paramOpcacheJIT))
	jitOn := jitOK && jit != opcacheJITOff

	// 开了 JIT 却关着 OPcache 是无意义组合（JIT 依赖 OPcache 的字节码），自动打开。
	switch {
	case enableSet:
		out = append(out, iniEntry{"opcache.enable", boolINI(enable)})
	case jitOn:
		out = append(out, iniEntry{"opcache.enable", "1"})
	}

	// CLI / cli-server SAPI 默认关闭 OPcache：不同时打开 enable_cli，
	// opcache.enable=1 在 CLI 程序上完全不生效（最常见的调优误区）。
	switch {
	case enableCLISet:
		out = append(out, iniEntry{"opcache.enable_cli", boolINI(enableCLI)})
	case enableSet:
		out = append(out, iniEntry{"opcache.enable_cli", boolINI(enable)})
	case jitOn:
		out = append(out, iniEntry{"opcache.enable_cli", "1"})
	}
	if v, ok := configInt(ctx, paramOpcacheMemoryConsumption); ok && v > 0 {
		out = append(out, iniEntry{"opcache.memory_consumption", strconv.Itoa(v)})
	}
	if v, ok := configInt(ctx, paramOpcacheMaxAcceleratedFiles); ok && v > 0 {
		out = append(out, iniEntry{"opcache.max_accelerated_files", strconv.Itoa(v)})
	}
	if validateTS, ok := configBool(ctx, paramOpcacheValidateTimestamps); ok {
		out = append(out, iniEntry{"opcache.validate_timestamps", boolINI(validateTS)})
	}
	if v, ok := configInt(ctx, paramOpcacheRevalidateFreq); ok && v >= 0 {
		out = append(out, iniEntry{"opcache.revalidate_freq", strconv.Itoa(v)})
	}
	bufferMB, bufferSet := configInt(ctx, paramOpcacheJITBufferSizeMB)
	if jitOK {
		out = append(out, iniEntry{"opcache.jit", jit})
		if jitOn && !bufferSet {
			// JIT 打开但 jit_buffer_size=0 时 JIT 实际不生效，自动补默认缓冲区。
			out = append(out, iniEntry{"opcache.jit_buffer_size", fmt.Sprintf("%dM", defaultJITBufferMB)})
		}
	}
	if bufferSet && bufferMB > 0 {
		out = append(out, iniEntry{"opcache.jit_buffer_size", fmt.Sprintf("%dM", bufferMB)})
	}

	// ---- 2. 内存与执行 ----
	if v, ok := configInt(ctx, paramMemoryLimitMB); ok {
		switch {
		case v < 0:
			out = append(out, iniEntry{"memory_limit", "-1"})
		case v > 0:
			out = append(out, iniEntry{"memory_limit", fmt.Sprintf("%dM", v)})
		}
	}
	if v, ok := configInt(ctx, paramMaxExecutionTime); ok && v >= 0 {
		out = append(out, iniEntry{"max_execution_time", strconv.Itoa(v)})
	}

	// ---- 3. 真实路径缓存 ----
	if v, ok := configInt(ctx, paramRealpathCacheSizeKB); ok && v > 0 {
		out = append(out, iniEntry{"realpath_cache_size", fmt.Sprintf("%dk", v)})
	}
	if v, ok := configInt(ctx, paramRealpathCacheTTL); ok && v >= 0 {
		out = append(out, iniEntry{"realpath_cache_ttl", strconv.Itoa(v)})
	}
	return out
}

// iniOverrides 返回 "key=value" 形式的可读清单（写入 Result.Data 便于审计追溯）。
func iniOverrides(ctx *adapter.Context) []string {
	entries := iniSettingsOf(ctx)
	if len(entries) == 0 {
		return nil
	}
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.String())
	}
	return out
}

// phpOptionArgs 返回注入 php / php-fpm 进程的 SAPI 选项（-c 自定义 ini + 若干 -d 覆盖）。
func phpOptionArgs(ctx *adapter.Context) []string {
	var args []string
	if ini := configString(ctx, paramPHPIni); ini != "" {
		// -c 只读引用：绝不修改调用方提供的 ini 文件。
		args = append(args, "-c", ini)
	}
	for _, e := range iniSettingsOf(ctx) {
		args = append(args, "-d", e.String())
	}
	return args
}

// listenPort 返回内置服务器 / php-fpm 的监听端口。
func listenPort(ctx *adapter.Context) int {
	if v, ok := configInt(ctx, paramListenPort); ok && v > 0 && v <= 65535 {
		return v
	}
	return defaultListenPort
}

// fpmPoolConfig 生成 php-fpm 的临时 pool 配置文本（[www] 段）。
//
// listen 恒输出（pool 配置必须声明监听地址），其余只输出调用方显式配置的项。
// 该文本写入文件后通过 `-y` 传给 php-fpm，进程退出即失效，不触碰系统配置。
//
// 监听地址随运行环境变化（与内置服务器同一条约定）：local 为 127.0.0.1:<port>
// （零回归），docker 为 0.0.0.0:<port>（否则宿主经端口发布访问会得到空响应）。
func fpmPoolConfig(ctx *adapter.Context, port int) string {
	if port <= 0 || port > 65535 {
		port = defaultListenPort
	}
	addr := adapter.ContainerListenAddr(ctx.RuntimeEnvironment(), port)
	if addr == "" {
		addr = fmt.Sprintf("127.0.0.1:%d", port)
	}
	lines := []string{"listen = " + addr}
	if pm, ok := normalizePM(configString(ctx, paramPM)); ok {
		lines = append(lines, "pm = "+pm)
	}
	if v, ok := configInt(ctx, paramPMMaxChildren); ok && v > 0 {
		lines = append(lines, fmt.Sprintf("pm.max_children = %d", v))
	}
	if v, ok := configInt(ctx, paramPMStartServers); ok && v > 0 {
		lines = append(lines, fmt.Sprintf("pm.start_servers = %d", v))
	}
	if v, ok := configInt(ctx, paramPMMinSpareServer); ok && v > 0 {
		lines = append(lines, fmt.Sprintf("pm.min_spare_servers = %d", v))
	}
	if v, ok := configInt(ctx, paramPMMaxSpareServer); ok && v > 0 {
		lines = append(lines, fmt.Sprintf("pm.max_spare_servers = %d", v))
	}
	header := "; RSI 生成的临时 php-fpm pool 配置（进程退出即失效，不修改系统配置）\n[www]\n"
	return header + strings.Join(lines, "\n") + "\n"
}

// validateFPMSettings 校验 php-fpm pool 参数的内部一致性。
//
// php-fpm 会直接拒绝不一致的配置（启动即失败），提前在 Adapter 侧拦截
// 可以给出比 php-fpm 日志更清晰的中文错误。
func validateFPMSettings(ctx *adapter.Context) error {
	pm, _ := normalizePM(configString(ctx, paramPM))
	maxChildren, hasMax := configInt(ctx, paramPMMaxChildren)
	maxSpare, hasMaxSpare := configInt(ctx, paramPMMaxSpareServer)
	minSpare, hasMinSpare := configInt(ctx, paramPMMinSpareServer)
	start, hasStart := configInt(ctx, paramPMStartServers)

	if hasMax && hasMaxSpare && maxSpare > maxChildren {
		return fmt.Errorf("pm_max_spare_servers(%d) 不能大于 pm_max_children(%d)", maxSpare, maxChildren)
	}
	if hasMinSpare && hasMaxSpare && minSpare > maxSpare {
		return fmt.Errorf("pm_min_spare_servers(%d) 不能大于 pm_max_spare_servers(%d)", minSpare, maxSpare)
	}
	// start_servers / spare 只对 dynamic 模式生效，static 模式下忽略。
	if pm == "static" {
		return nil
	}
	if hasStart && hasMinSpare && start < minSpare {
		return fmt.Errorf("pm_start_servers(%d) 不能小于 pm_min_spare_servers(%d)", start, minSpare)
	}
	if hasStart && hasMaxSpare && start > maxSpare {
		return fmt.Errorf("pm_start_servers(%d) 不能大于 pm_max_spare_servers(%d)", start, maxSpare)
	}
	return nil
}

// writeTempFPMConfig 把 pool 配置写入临时文件并返回路径（调用方负责清理）。
func writeTempFPMConfig(text string) (string, error) {
	f, err := os.CreateTemp("", "rsi-php-fpm-*.conf")
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	if _, werr := f.WriteString(text); werr != nil {
		_ = os.Remove(f.Name())
		return "", werr
	}
	return f.Name(), nil
}

// serveFPMConfigPath 是 php-fpm pool 配置在**容器内**的固定路径（由 ExtraMounts 只读挂载）。
//
// 用固定路径而不是随机名：命令因此完全可复现（同一配置产出同一命令），
// 也不会有「宿主路径泄进容器命令」的任何可能。
const serveFPMConfigPath = "/rsi/fpm/pool.conf"

// serveFPMConfigDirName 是 work_dir 内存放 pool 配置的子目录名（容器内 -w 之下）。
//
// `.rsi` 是**平台保留目录名**：若用户工程已有同名目录（里有自己的内容），需要改名或改此常量，
// 否则 pool 配置会与用户文件混在一起（Stop 只删自己写的那一个文件，不会删目录）。
const serveFPMConfigDirName = ".rsi"

// writeServeFPMConfig 把 pool 配置写进 work_dir 并返回宿主路径（调用方负责清理）。
//
// 为什么写进 work_dir：容器里只有 work_dir（以及显式 mounts）是可见的，宿主 /tmp 不存在，
// `-y /tmp/rsi-php-fpm-xxx.conf` 在容器内只会得到 "failed to open configuration file"。
// 写进 work_dir 后用 ExtraMounts 只读挂到 serveFPMConfigPath，命令里就只出现容器内路径。
//
// 写入位置是 `<work_dir>/.rsi/`：`.rsi` 是平台保留目录名，用户工程若已有同名目录需改名。
// work_dir 不可写时返回明确可操作错误（而不是让 php-fpm 在容器里神秘退出）。
func writeServeFPMConfig(workDir, text string) (string, error) {
	base := strings.TrimSpace(workDir)
	if base == "" {
		return "", errors.New("php-fpm + docker 需要工作目录存放 pool 配置，但 work_dir 为空；fpm + docker 暂不支持该场景，请改用 serve_mode=builtin")
	}
	dir := filepath.Join(base, serveFPMConfigDirName)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("php-fpm + docker 需要在工作目录内写 pool 配置（%s），创建目录失败：%w；fpm + docker 暂不支持只读工作目录，请改用 serve_mode=builtin", dir, err)
	}
	f, err := os.CreateTemp(dir, "php-fpm-*.conf")
	if err != nil {
		return "", fmt.Errorf("php-fpm + docker 需要在工作目录内写 pool 配置（%s），创建文件失败：%w；fpm + docker 暂不支持只读工作目录，请改用 serve_mode=builtin", dir, err)
	}
	defer func() { _ = f.Close() }()
	if _, werr := f.WriteString(text); werr != nil {
		_ = os.Remove(f.Name())
		return "", fmt.Errorf("写入 php-fpm pool 配置失败（%s）：%w；fpm + docker 暂不支持只读工作目录，请改用 serve_mode=builtin", f.Name(), werr)
	}
	return f.Name(), nil
}
