//! rust-demo —— RSI 平台的 Rust 示例程序（验证 rust-adapter 端到端接入）。
//!
//! 目标：作为一个「可重复、可配置、可验证」的被优化程序，覆盖 rust-adapter 的运行链路
//! （发现 Cargo.toml → cargo build → 运行产物 → 解析指标 → 校验正确性）。
//!
//! 命令行协议（与 examples/go-demo 完全一致）：
//!   --mode=once|bench|serve   运行模式（默认 once）
//!   --workers=N               工作负载并行度（默认 4）
//!   --size=N                  工作负载规模（默认 1000000）
//!   --iterations=N            迭代轮数（once 默认 1，bench 默认 3）
//!   --version                 打印版本号
//!
//! 标准输出协议（rust-adapter 按字段名解析，不可改名）：
//!   {"status","throughput","latency_ms","cpu_seconds","memory_bytes","checksum",
//!    "correctness","workers","size","iterations"}
//!
//! 设计约束：
//!   - **不引入任何外部 crate**（离线环境无 crates.io 也能 cargo build）：
//!     线程用 std::thread，计时用 std::time::Instant，CPU/内存自省读 /proc；
//!   - checksum 与其它语言的 demo 完全对齐：SHA-256(sum) 的前 8 字节（hex），
//!     为此在文件末尾内联了一份 SHA-256 实现（标准库不提供哈希，且不允许引入外部 crate）；
//!   - 工作负载是「确定性分片并行求和」，结果必须等于解析解 size*(size-1)/2。

use std::collections::HashMap;
use std::env;
use std::fs;
use std::thread;
use std::time::Instant;

/// 程序版本（供 Adapter 做版本识别）。
const DEMO_VERSION: &str = "1.0.0";

/// 默认负载规模（与 adapter LoadDimensions 默认值一致）。
const DEFAULT_SIZE: usize = 1_000_000;

/// 默认并行度（与 adapter LoadDimensions 默认值一致）。
const DEFAULT_WORKERS: usize = 4;

/// bench 模式的默认迭代轮数。
const DEFAULT_BENCH_ITERATIONS: u32 = 3;

/// Linux 用户态时钟频率（USER_HZ）。x86_64 / aarch64 的 Linux 恒为 100。
const CLOCK_TICKS_PER_SECOND: f64 = 100.0;

/// 单次负载运行的结构化结果（stdout 单行 JSON）。
struct DemoResult {
    /// 是否成功（决定 status 字段与退出码）。
    ok: bool,
    /// 吞吐量（ops/sec）。
    throughput: f64,
    /// 总耗时（毫秒）。
    latency_ms: f64,
    /// CPU 时间（秒，用户态 + 内核态）。
    cpu_seconds: f64,
    /// 峰值常驻内存（字节）。
    memory_bytes: u64,
    /// 结果哈希（确定性）。
    checksum: String,
    /// 并行结果是否等于解析解。
    correctness: bool,
    /// 并行度。
    workers: usize,
    /// 负载规模。
    size: usize,
    /// 迭代轮数。
    iterations: u32,
    /// 可执行文件体积（字节，Rust 特有指标：strip/LTO 的收益可直接观测）。
    binary_bytes: u64,
    /// 错误信息（status=error 时存在）。
    error: Option<String>,
}

impl DemoResult {
    /// 构造一个失败结果（保留其余字段，便于 adapter 诊断）。
    fn error(message: impl Into<String>, workers: usize, size: usize, iterations: u32) -> Self {
        DemoResult {
            ok: false,
            throughput: 0.0,
            latency_ms: 0.0,
            cpu_seconds: 0.0,
            memory_bytes: 0,
            checksum: String::new(),
            correctness: false,
            workers,
            size,
            iterations,
            binary_bytes: binary_bytes(),
            error: Some(message.into()),
        }
    }

    /// 序列化为单行 JSON（手工拼装，保证字段名与数值格式完全可控）。
    fn to_json(&self) -> String {
        let mut out = String::with_capacity(320);
        out.push('{');
        out.push_str(&format!(
            "\"status\":\"{}\",",
            if self.ok { "ok" } else { "error" }
        ));
        out.push_str(&format!("\"throughput\":{:.6},", finite(self.throughput)));
        out.push_str(&format!("\"latency_ms\":{:.6},", finite(self.latency_ms)));
        out.push_str(&format!("\"cpu_seconds\":{:.6},", finite(self.cpu_seconds)));
        out.push_str(&format!("\"memory_bytes\":{},", self.memory_bytes));
        out.push_str(&format!("\"checksum\":\"{}\",", self.checksum));
        out.push_str(&format!(
            "\"correctness\":{},",
            if self.correctness { "true" } else { "false" }
        ));
        out.push_str(&format!("\"workers\":{},", self.workers));
        out.push_str(&format!("\"size\":{},", self.size));
        out.push_str(&format!("\"iterations\":{},", self.iterations));
        out.push_str(&format!("\"binary_bytes\":{}", self.binary_bytes));
        if let Some(err) = &self.error {
            out.push_str(",\"error\":\"");
            out.push_str(&escape_json(err));
            out.push('"');
        }
        out.push('}');
        out
    }
}

/// 把非有限浮点数归一化为 0（JSON 不支持 NaN / Infinity）。
fn finite(v: f64) -> f64 {
    if v.is_finite() {
        v
    } else {
        0.0
    }
}

/// JSON 字符串转义（只处理错误信息里可能出现的控制字符与引号）。
fn escape_json(s: &str) -> String {
    let mut out = String::with_capacity(s.len());
    for c in s.chars() {
        match c {
            '"' => out.push_str("\\\""),
            '\\' => out.push_str("\\\\"),
            '\n' => out.push_str("\\n"),
            '\r' => out.push_str("\\r"),
            '\t' => out.push_str("\\t"),
            c if (c as u32) < 0x20 => out.push_str(&format!("\\u{:04x}", c as u32)),
            c => out.push(c),
        }
    }
    out
}

/// 解析 `--key=value` / `--flag` 形式的命令行参数。
fn parse_args(argv: &[String]) -> HashMap<String, String> {
    let mut flags = HashMap::new();
    for raw in argv {
        let Some(body) = raw.strip_prefix("--") else {
            continue;
        };
        match body.split_once('=') {
            Some((key, value)) => {
                flags.insert(key.to_string(), value.to_string());
            }
            None => {
                flags.insert(body.to_string(), String::from("true"));
            }
        }
    }
    flags
}

/// 读取正整数参数：命令行 > 环境变量 > 默认值；非法值一律回退默认值。
fn positive_int(flags: &HashMap<String, String>, key: &str, env_key: &str, fallback: usize) -> usize {
    if let Some(raw) = flags.get(key) {
        if let Ok(parsed) = raw.trim().parse::<usize>() {
            if parsed > 0 {
                return parsed;
            }
        }
    }
    if !env_key.is_empty() {
        if let Ok(raw) = env::var(env_key) {
            if let Ok(parsed) = raw.trim().parse::<usize>() {
                if parsed > 0 {
                    return parsed;
                }
            }
        }
    }
    fallback
}

/// 读取整个文件内容（失败返回 None，用于 /proc 自省）。
fn read_proc(path: &str) -> Option<String> {
    fs::read_to_string(path).ok()
}

/// 读取当前进程累计 CPU 时间（秒，用户态 + 内核态）。
///
/// 优先读 `/proc/self/schedstat`（首字段是累计在 CPU 上执行的**纳秒**数，分辨率足够）；
/// 内核未开启 SCHEDSTATS 时回退 `/proc/self/stat`（100Hz 滴答）。
/// 两者都取不到（非 Linux / 受限容器）时返回 0，不影响正确性判定。
fn cpu_seconds() -> f64 {
    if let Some(seconds) = schedstat_cpu_seconds() {
        return seconds;
    }
    stat_cpu_seconds()
}

/// 从 /proc/self/schedstat 读取累计 CPU 时间（纳秒 → 秒）。
fn schedstat_cpu_seconds() -> Option<f64> {
    let content = read_proc("/proc/self/schedstat")?;
    let first = content.split_whitespace().next()?;
    let nanos: u64 = first.parse().ok()?;
    Some(nanos as f64 / 1e9)
}

/// 从 /proc/self/stat 读取累计 CPU 时间（时钟滴答 → 秒）。
///
/// 注意 comm 字段（第 2 个）可能含空格，因此先定位最后一个 ')' 再分列。
fn stat_cpu_seconds() -> f64 {
    let Some(content) = read_proc("/proc/self/stat") else {
        return 0.0;
    };
    let Some(close) = content.rfind(')') else {
        return 0.0;
    };
    let rest = &content[close + 1..];
    // rest 的第 1 个字段对应整行的第 3 个字段（state），utime/stime 是第 14/15 个。
    let fields: Vec<&str> = rest.split_whitespace().collect();
    if fields.len() < 13 {
        return 0.0;
    }
    let utime: f64 = fields[11].parse().unwrap_or(0.0);
    let stime: f64 = fields[12].parse().unwrap_or(0.0);
    (utime + stime) / CLOCK_TICKS_PER_SECOND
}

/// 读取当前进程的峰值常驻内存（字节）。
///
/// 实现：解析 /proc/self/status 的 VmHWM（peak resident set size）。
/// 这是「内存峰值」的真实口径；容器/非 Linux 平台取不到时返回 0（不影响正确性）。
fn peak_memory_bytes() -> u64 {
    let Some(status) = read_proc("/proc/self/status") else {
        return 0;
    };
    for line in status.lines() {
        if let Some(rest) = line.strip_prefix("VmHWM:") {
            let kb: u64 = rest
                .split_whitespace()
                .next()
                .and_then(|v| v.parse().ok())
                .unwrap_or(0);
            return kb * 1024;
        }
    }
    0
}

/// 读取当前可执行文件的体积（字节）。
fn binary_bytes() -> u64 {
    env::current_exe()
        .ok()
        .and_then(|p| fs::metadata(p).ok())
        .map(|m| m.len())
        .unwrap_or(0)
}

/// 并行求和：把 `[0, size)` 确定性划分为 `workers` 个分片，每个分片一个线程。
///
/// 使用 `std::thread::scope`（Rust 1.63+）避免 Arc/Mutex：每个线程只返回自己的
/// 分片和，主线程 join 后汇总，因此结果与调度顺序无关，一定等于解析解。
fn parallel_sum(size: usize, workers: usize) -> u64 {
    if size == 0 {
        return 0;
    }
    let workers = workers.max(1).min(size);
    let chunk = size / workers;

    thread::scope(|scope| {
        let mut handles = Vec::with_capacity(workers);
        for w in 0..workers {
            let start = w * chunk;
            let end = if w == workers - 1 { size } else { start + chunk };
            handles.push(scope.spawn(move || {
                let mut local: u64 = 0;
                for i in start..end {
                    local += i as u64;
                }
                local
            }));
        }
        handles
            .into_iter()
            .map(|h| h.join().unwrap_or(0))
            .sum::<u64>()
    })
}

/// 校验求和结果是否等于解析解 `0 + 1 + ... + (size-1) = size*(size-1)/2`。
fn sum_is_correct(size: usize, sum: u64) -> bool {
    let expected = (size as u64).wrapping_mul(size.saturating_sub(1) as u64) / 2;
    sum == expected && size > 0
}

/// 计算与其它语言 demo 完全一致的校验和：SHA-256(sum) 前 8 字节的十六进制（16 个字符）。
///
/// 与 examples/go-demo 的 `sha256.Sum256(...)[:8]` 语义一致，
/// 因此同一 size 下 4 种语言的 demo 会输出完全相同的 checksum——
/// 这本身就是「同一套协议」最直接的可验证证据。
fn checksum_of(sum: u64) -> String {
    sha256_hex16(sum.to_string().as_bytes())
}

/// 计算 SHA-256 摘要并返回前 16 个十六进制字符。
///
/// 仅使用标准库（无外部 crate，保证离线可构建）：实现严格遵循 FIPS 180-4。
fn sha256_hex16(data: &[u8]) -> String {
    /// SHA-256 轮常量（FIPS 180-4 §4.2.2）。
    const K: [u32; 64] = [
        0x428a2f98, 0x71374491, 0xb5c0fbcf, 0xe9b5dba5, 0x3956c25b, 0x59f111f1, 0x923f82a4,
        0xab1c5ed5, 0xd807aa98, 0x12835b01, 0x243185be, 0x550c7dc3, 0x72be5d74, 0x80deb1fe,
        0x9bdc06a7, 0xc19bf174, 0xe49b69c1, 0xefbe4786, 0x0fc19dc6, 0x240ca1cc, 0x2de92c6f,
        0x4a7484aa, 0x5cb0a9dc, 0x76f988da, 0x983e5152, 0xa831c66d, 0xb00327c8, 0xbf597fc7,
        0xc6e00bf3, 0xd5a79147, 0x06ca6351, 0x14292967, 0x27b70a85, 0x2e1b2138, 0x4d2c6dfc,
        0x53380d13, 0x650a7354, 0x766a0abb, 0x81c2c92e, 0x92722c85, 0xa2bfe8a1, 0xa81a664b,
        0xc24b8b70, 0xc76c51a3, 0xd192e819, 0xd6990624, 0xf40e3585, 0x106aa070, 0x19a4c116,
        0x1e376c08, 0x2748774c, 0x34b0bcb5, 0x391c0cb3, 0x4ed8aa4a, 0x5b9cca4f, 0x682e6ff3,
        0x748f82ee, 0x78a5636f, 0x84c87814, 0x8cc70208, 0x90befffa, 0xa4506ceb, 0xbef9a3f7,
        0xc67178f2,
    ];

    // 初始哈希值（FIPS 180-4 §5.3.3）。
    let mut h: [u32; 8] = [
        0x6a09e667, 0xbb67ae85, 0x3c6ef372, 0xa54ff53a, 0x510e527f, 0x9b05688c, 0x1f83d9ab,
        0x5be0cd19,
    ];

    // 消息填充：0x80 + 若干 0x00 + 64 位大端比特长度，使总长为 64 字节的整数倍。
    let mut msg = data.to_vec();
    let bit_len = (data.len() as u64).wrapping_mul(8);
    msg.push(0x80);
    while msg.len() % 64 != 56 {
        msg.push(0x00);
    }
    msg.extend_from_slice(&bit_len.to_be_bytes());

    for block in msg.chunks_exact(64) {
        let mut w = [0u32; 64];
        for i in 0..16 {
            w[i] = u32::from_be_bytes([
                block[i * 4],
                block[i * 4 + 1],
                block[i * 4 + 2],
                block[i * 4 + 3],
            ]);
        }
        for i in 16..64 {
            let s0 = w[i - 15].rotate_right(7) ^ w[i - 15].rotate_right(18) ^ (w[i - 15] >> 3);
            let s1 = w[i - 2].rotate_right(17) ^ w[i - 2].rotate_right(19) ^ (w[i - 2] >> 10);
            w[i] = w[i - 16]
                .wrapping_add(s0)
                .wrapping_add(w[i - 7])
                .wrapping_add(s1);
        }

        let (mut a, mut b, mut c, mut d) = (h[0], h[1], h[2], h[3]);
        let (mut e, mut f, mut g, mut hh) = (h[4], h[5], h[6], h[7]);

        for i in 0..64 {
            let s1 = e.rotate_right(6) ^ e.rotate_right(11) ^ e.rotate_right(25);
            let ch = (e & f) ^ ((!e) & g);
            let temp1 = hh
                .wrapping_add(s1)
                .wrapping_add(ch)
                .wrapping_add(K[i])
                .wrapping_add(w[i]);
            let s0 = a.rotate_right(2) ^ a.rotate_right(13) ^ a.rotate_right(22);
            let maj = (a & b) ^ (a & c) ^ (b & c);
            let temp2 = s0.wrapping_add(maj);

            hh = g;
            g = f;
            f = e;
            e = d.wrapping_add(temp1);
            d = c;
            c = b;
            b = a;
            a = temp1.wrapping_add(temp2);
        }

        h[0] = h[0].wrapping_add(a);
        h[1] = h[1].wrapping_add(b);
        h[2] = h[2].wrapping_add(c);
        h[3] = h[3].wrapping_add(d);
        h[4] = h[4].wrapping_add(e);
        h[5] = h[5].wrapping_add(f);
        h[6] = h[6].wrapping_add(g);
        h[7] = h[7].wrapping_add(hh);
    }

    // 前 8 字节 = 前两个 word，对应 16 个十六进制字符。
    format!("{:08x}{:08x}", h[0], h[1])
}

/// 执行一次完整负载（iterations 轮）并汇总指标。
fn run_workload(size: usize, workers: usize, iterations: u32) -> DemoResult {
    if size == 0 || iterations == 0 {
        return DemoResult::error("size 与 iterations 必须为正整数", workers, size, iterations);
    }

    let cpu_before = cpu_seconds();
    let started = Instant::now();

    let mut sum: u64 = 0;
    let mut latency_ms = 0.0_f64;
    let mut cpu_accum = 0.0_f64;
    let mut all_correct = true;

    for _ in 0..iterations {
        let round_cpu_before = cpu_seconds();
        let round_started = Instant::now();
        let round_sum = parallel_sum(size, workers);
        let round_elapsed = round_started.elapsed();
        let round_cpu = cpu_seconds() - round_cpu_before;

        latency_ms += round_elapsed.as_secs_f64() * 1000.0;
        cpu_accum += round_cpu;
        sum = round_sum;
        all_correct &= sum_is_correct(size, round_sum);
    }

    let wall_seconds = started.elapsed().as_secs_f64();
    let process_cpu = cpu_seconds() - cpu_before;
    // 小负载下 /proc 的 100Hz 分辨率可能让分项累加为 0，取两者较大值保证指标可解释。
    let cpu_seconds_total = process_cpu.max(cpu_accum);

    DemoResult {
        ok: true,
        throughput: if wall_seconds > 0.0 {
            (size as f64) * f64::from(iterations) / wall_seconds
        } else {
            0.0
        },
        latency_ms,
        cpu_seconds: cpu_seconds_total,
        memory_bytes: peak_memory_bytes(),
        checksum: checksum_of(sum),
        correctness: all_correct,
        workers,
        size,
        iterations,
        binary_bytes: binary_bytes(),
        error: None,
    }
}

/// 常驻模式：周期性输出心跳指标，直到进程被终止。
fn serve(workers: usize) -> ! {
    eprintln!("rust-demo {} serving with workers={}", DEMO_VERSION, workers);
    loop {
        println!("{{\"status\":\"running\",\"workers\":{}}}", workers);
        thread::sleep(std::time::Duration::from_secs(1));
    }
}

/// 程序入口。
fn main() {
    let argv: Vec<String> = env::args().skip(1).collect();
    let flags = parse_args(&argv);

    if flags.contains_key("version") {
        println!("rust-demo {}", DEMO_VERSION);
        return;
    }

    let mode = flags
        .get("mode")
        .map(|s| s.as_str())
        .unwrap_or("once")
        .to_string();
    let size = positive_int(&flags, "size", "DEMO_SIZE", DEFAULT_SIZE);
    let default_iterations = if mode == "bench" {
        DEFAULT_BENCH_ITERATIONS as usize
    } else {
        1
    };
    let iterations =
        positive_int(&flags, "iterations", "DEMO_ITERATIONS", default_iterations) as u32;
    // workers 优先命令行，其次 WORKERS / RAYON_NUM_THREADS（Rust 生态常见约定）。
    let workers = flags
        .get("workers")
        .and_then(|v| v.trim().parse::<usize>().ok())
        .filter(|v| *v > 0)
        .or_else(|| {
            env::var("WORKERS")
                .ok()
                .and_then(|v| v.trim().parse::<usize>().ok())
                .filter(|v| *v > 0)
        })
        .or_else(|| {
            env::var("RAYON_NUM_THREADS")
                .ok()
                .and_then(|v| v.trim().parse::<usize>().ok())
                .filter(|v| *v > 0)
        })
        .unwrap_or(DEFAULT_WORKERS);

    if mode == "serve" {
        serve(workers);
    }

    let result = run_workload(size, workers, iterations);
    println!("{}", result.to_json());
    if !result.ok {
        std::process::exit(1);
    }
}
