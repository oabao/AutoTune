<?php
/**
 * php-demo —— RSI 平台的 PHP 示例程序（验证 php-adapter 端到端接入）。
 *
 * 目标：作为一个「可重复、可配置、可验证」的被优化程序，覆盖 php-adapter 的运行链路：
 *   - 参数配置：size（--size=N）、rounds（--rounds=N，对应其它语言的 iterations 语义）、
 *     mode（--mode=once|bench|serve）；PHP 没有线程池，workers 固定为 1。
 *   - 可重复工作负载：对 [0, size) 的整数求和 + 逐轮累加，输出确定性 checksum。
 *   - 正确性验证：求和结果必须等于解析解 size*(size-1)/2，输出 correctness 布尔。
 *   - 运行指标：throughput（ops/sec）、latency_ms（hrtime 高精度计时）、
 *     cpu_seconds（getrusage）、memory_bytes / peak_memory_bytes。
 *   - 版本识别：--version。
 *
 * 标准输出协议（与 examples/go-demo 一致，供 php-adapter 解析）：
 *   {"status","throughput","latency_ms","cpu_seconds","memory_bytes","checksum",
 *    "correctness","workers","size","rounds"}
 *
 * 约束：
 *   - 除结果 JSON 外不向 stdout 输出任何内容（警告/日志一律走 STDERR），
 *     避免适配器的 JSON 提取逻辑被噪声干扰；
 *   - JSON 手工拼装而非 json_encode：PHP 的浮点序列化在极大/极小时会产出
 *     1.0E+9 之类的科学计数法，手工按 %.6f 输出可保证适配器解析稳定。
 */

declare(strict_types=1);

/*
 * —— 非 CLI SAPI（`php -S` 的 cli-server）兼容 ——
 *
 * 平台把「serve」定义为「可在容器里被 HTTP 探活的长驻服务」，php 的内置服务器
 * （`php -S 0.0.0.0:<port> -t ./`）对每个请求重新执行本脚本。cli-server 与 CLI 的差别
 * 会让本脚本在 HTTP 请求下直接致命错误，而且**HTTP 状态码仍是 200**（只有响应体是
 * Fatal error 文本），探活完全察觉不到：
 *
 *   1. `STDOUT` / `STDERR` 常量只在 CLI SAPI 定义；缺失时 `fwrite('STDOUT', ...)` 会抛
 *      「fwrite() expects parameter 1 to be resource, string given」。
 *   2. `$argv` 在 cli-server 下不存在；`main(array $argv)` 收到 null 会抛 TypeError。
 *
 * 这里把 STDOUT 映射到 SAPI 的输出流（web 下即响应体）、$argv 归一为空数组，
 * 使 GET / 返回一次完整负载结果（字段与 once 模式完全一致）；CLI 行为逐字节不变。
 */
if (!defined('STDOUT')) {
    define('STDOUT', fopen('php://output', 'wb'));
}
if (!defined('STDERR')) {
    define('STDERR', fopen('php://stderr', 'wb'));
}

/** 程序版本（供 Adapter 做版本识别）。 */
const DEMO_VERSION = '1.0.0';

/** 默认参数（与 adapter 的 LoadDimensions 默认值保持一致）。 */
const DEFAULT_SIZE = 1000000;
const DEFAULT_ROUNDS = 3;

/** 合法规模上限：解析解 size*(size-1)/2 必须落在 64 位有符号整数内。 */
const MAX_SIZE = 100000000;

/**
 * 解析 `--key=value` / `--flag` 形式的命令行参数。
 *
 * PHP 的 CLI 参数只出现在 $argv 里（$argv[0] 是脚本路径），没有内置解析器，
 * 因此这里手工解析，规则与其它语言的 demo 完全一致。
 *
 * @param array<int,string> $argv 原始命令行参数
 * @return array{flags: array<string,string|bool>, positionals: array<int,string>}
 */
function parse_args(array $argv): array
{
    $flags = [];
    $positionals = [];
    $count = count($argv);
    for ($i = 1; $i < $count; $i++) {
        $raw = $argv[$i];
        if (strncmp($raw, '--', 2) !== 0) {
            $positionals[] = $raw;
            continue;
        }
        $body = substr($raw, 2);
        $eq = strpos($body, '=');
        if ($eq === false) {
            $flags[$body] = true;
        } else {
            $flags[substr($body, 0, $eq)] = substr($body, $eq + 1);
        }
    }
    return ['flags' => $flags, 'positionals' => $positionals];
}

/**
 * 读取正整数参数：命令行 > 环境变量 > 默认值。
 *
 * @param array<string,string|bool> $flags 命令行参数
 * @param array<int,string> $names 候选键名（支持 rounds / iterations 同义键）
 * @param int $fallback 默认值
 * @param string $envKey 可选的环境变量名
 * @return int 生效参数值
 */
function positive_int(array $flags, array $names, int $fallback, string $envKey = ''): int
{
    foreach ($names as $name) {
        if (!array_key_exists($name, $flags) || $flags[$name] === true) {
            continue;
        }
        $raw = trim((string)$flags[$name]);
        if ($raw !== '' && ctype_digit($raw) && (int)$raw > 0) {
            return (int)$raw;
        }
    }
    if ($envKey !== '') {
        $envRaw = getenv($envKey);
        if ($envRaw !== false) {
            $envRaw = trim($envRaw);
            if ($envRaw !== '' && ctype_digit($envRaw) && (int)$envRaw > 0) {
                return (int)$envRaw;
            }
        }
    }
    return $fallback;
}

/**
 * 当前进程累计的 CPU 时间（秒），用户态 + 内核态。
 *
 * @return float CPU 秒数
 */
function cpu_seconds(): float
{
    $usage = getrusage();
    if (!is_array($usage)) {
        return 0.0;
    }
    $user = (float)($usage['ru_utime.tv_sec'] ?? 0) + (float)($usage['ru_utime.tv_usec'] ?? 0) / 1e6;
    $sys = (float)($usage['ru_stime.tv_sec'] ?? 0) + (float)($usage['ru_stime.tv_usec'] ?? 0) / 1e6;
    return $user + $sys;
}

/**
 * 当前高精度时间戳（纳秒）。
 *
 * hrtime() 需要 PHP 7.3+；老版本（如 7.0）回退到 microtime()，
 * 保证 demo 在尽量宽的 PHP 版本区间内都能运行（适配器支持 >= 7.4，但降级路径零成本）。
 *
 * @return int 纳秒
 */
function now_ns(): int
{
    if (function_exists('hrtime')) {
        return hrtime(true);
    }
    return (int)round(microtime(true) * 1e9);
}

/**
 * 计算解析解：0 + 1 + ... + (size-1)。
 *
 * @param int $size 元素个数
 * @return int 期望和
 */
function expected_sum(int $size): int
{
    return intdiv($size * ($size - 1), 2);
}

/**
 * 执行一轮求和负载。
 *
 * 单轮内部再做 1 次求和，但把循环拆成「按块累加 + 块间汇总」两段，
 * 与 go-demo 的分片思路一致（PHP CLI 无共享内存线程，因此块内串行）。
 *
 * @param int $size 负载规模
 * @return array{sum:int, latency_ms:float, cpu_seconds:float, correct:bool}
 */
function run_round(int $size): array
{
    $cpuBefore = cpu_seconds();
    $startedAt = now_ns();

    $blocks = 8;
    $blockSize = intdiv($size, $blocks);
    if ($blockSize < 1) {
        $blockSize = 1;
    }
    $partials = 0;
    for ($b = 0; $b < $blocks; $b++) {
        $start = $b * $blockSize;
        $end = ($b === $blocks - 1) ? $size : $start + $blockSize;
        if ($start >= $size) {
            break;
        }
        $local = 0;
        for ($i = $start; $i < $end; $i++) {
            $local += $i;
        }
        $partials += $local;
    }

    $elapsedNs = now_ns() - $startedAt;
    $cpuUsed = cpu_seconds() - $cpuBefore;

    return [
        'sum' => $partials,
        'latency_ms' => $elapsedNs / 1e6,
        'cpu_seconds' => $cpuUsed,
        'correct' => $partials === expected_sum($size),
    ];
}

/**
 * 执行一次完整负载（rounds 轮）并汇总为协议结果。
 *
 * @param int $size 负载规模
 * @param int $rounds 轮数
 * @return array<string,mixed> 结果数组
 */
function run_workload(int $size, int $rounds): array
{
    if ($size <= 0 || $size > MAX_SIZE) {
        return [
            'status' => 'error',
            'throughput' => 0.0,
            'latency_ms' => 0.0,
            'cpu_seconds' => 0.0,
            'memory_bytes' => 0,
            'checksum' => '',
            'correctness' => false,
            'workers' => 1,
            'size' => $size,
            'rounds' => $rounds,
            'error' => 'size 必须在 1..' . MAX_SIZE . ' 之间，实际 ' . $size,
        ];
    }

    $totalLatencyMs = 0.0;
    $totalCpuSeconds = 0.0;
    $allCorrect = true;
    $lastSum = 0;

    for ($round = 0; $round < $rounds; $round++) {
        $r = run_round($size);
        $totalLatencyMs += $r['latency_ms'];
        $totalCpuSeconds += $r['cpu_seconds'];
        $allCorrect = $allCorrect && $r['correct'];
        $lastSum = $r['sum'];
    }

    $totalSeconds = $totalLatencyMs / 1000.0;
    $peak = memory_get_peak_usage(true);

    return [
        'status' => 'ok',
        'throughput' => $totalSeconds > 0 ? ($size * $rounds) / $totalSeconds : 0.0,
        'latency_ms' => $totalLatencyMs,
        'cpu_seconds' => $totalCpuSeconds,
        'memory_bytes' => $peak,
        'peak_memory_bytes' => $peak,
        'checksum' => substr(hash('sha256', (string)$lastSum), 0, 16),
        'correctness' => $allCorrect,
        'workers' => 1,
        'size' => $size,
        'rounds' => $rounds,
    ];
}

/**
 * 把结果数组序列化为单行 JSON（浮点固定 6 位小数，避免科学计数法）。
 *
 * @param array<string,mixed> $result 结果数组
 * @return string 单行 JSON
 */
function encode_result(array $result): string
{
    $strings = ['status', 'checksum', 'error'];
    $ints = ['memory_bytes', 'peak_memory_bytes', 'workers', 'size', 'rounds'];
    $floats = ['throughput', 'latency_ms', 'cpu_seconds'];
    $bools = ['correctness'];

    $parts = [];
    foreach ($strings as $key) {
        if (!array_key_exists($key, $result)) {
            continue;
        }
        $parts[] = json_encode($key) . ':' . json_encode((string)$result[$key]);
    }
    foreach ($ints as $key) {
        if (!array_key_exists($key, $result)) {
            continue;
        }
        $parts[] = json_encode($key) . ':' . (string)(int)$result[$key];
    }
    foreach ($floats as $key) {
        if (!array_key_exists($key, $result)) {
            continue;
        }
        $parts[] = json_encode($key) . ':' . number_format((float)$result[$key], 6, '.', '');
    }
    foreach ($bools as $key) {
        if (!array_key_exists($key, $result)) {
            continue;
        }
        $parts[] = json_encode($key) . ':' . ($result[$key] ? 'true' : 'false');
    }
    return '{' . implode(',', $parts) . '}';
}

/**
 * 常驻模式：周期性输出心跳指标，直到收到 SIGTERM / SIGINT。
 *
 * @param int $workers 并行度（PHP CLI 恒为 1）
 * @return void
 */
function serve(int $workers): void
{
    fwrite(STDERR, 'php-demo ' . DEMO_VERSION . ' serving with workers=' . $workers . PHP_EOL);
    // 无常驻事件循环需求：用短睡眠循环即可，SIGTERM 由 PHP 默认行为终止进程。
    while (true) {
        fwrite(STDOUT, '{"status":"running","workers":' . $workers . '}' . PHP_EOL);
        sleep(1);
    }
}

/**
 * 程序入口。
 *
 * @param array<int,string> $argv 原始命令行参数
 * @return int 进程退出码
 */
function main(array $argv): int
{
    $parsed = parse_args($argv);
    $flags = $parsed['flags'];

    if (array_key_exists('version', $flags)) {
        fwrite(STDOUT, 'php-demo ' . DEMO_VERSION . PHP_EOL);
        return 0;
    }

    $mode = isset($flags['mode']) && is_string($flags['mode']) ? $flags['mode'] : 'once';
    $size = positive_int($flags, ['size'], DEFAULT_SIZE, 'DEMO_SIZE');
    $rounds = positive_int($flags, ['rounds', 'iterations'], DEFAULT_ROUNDS, 'DEMO_ROUNDS');

    if ($mode === 'serve') {
        serve(1);
        return 0;
    }

    $result = run_workload($size, $rounds);
    fwrite(STDOUT, encode_result($result) . PHP_EOL);
    return $result['status'] === 'ok' ? 0 : 1;
}

// cli-server（`php -S`）下没有 $argv：归一为空数组 → 走默认 once 分支，
// 每个 HTTP 请求返回一次完整负载结果（正是 serve 模式下 GET / 的契约）。
$argv = isset($argv) && is_array($argv) ? $argv : array();
if (PHP_SAPI === 'cli-server') {
    header('Content-Type: application/json; charset=utf-8');
    header('Cache-Control: no-store');
}
exit(main($argv));
