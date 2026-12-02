using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Globalization;
using System.Security.Cryptography;
using System.Text;
using System.Threading;
using System.Threading.Tasks;

namespace CSharpDemo
{
    /// <summary>
    /// C# 示例程序：验证 csharp-adapter 的端到端接入（发现 → 构建 → 运行 → 采指标 → 校验正确性）。
    ///
    /// 目标程序约定（与 examples/go-demo 完全一致）：
    ///   --mode=once|bench|serve   运行模式（默认 once）
    ///   --workers=N               工作负载并行度（默认 4）
    ///   --size=N                  工作负载规模（默认 1000000）
    ///   --iterations=N            迭代轮数（once 默认 1，bench 默认 3）
    ///   --version                 打印版本号
    ///
    /// 标准输出协议（csharp-adapter 按字段名解析，不可改名）：
    ///   {"status","throughput","latency_ms","cpu_seconds","memory_bytes","checksum",
    ///    "correctness","workers","size","iterations"}
    ///
    /// 工作负载：把 [0, size) 的整数求和按 workers 分片并行执行。分片是「确定性划分」，
    /// 因此无论线程调度顺序如何，最终结果都必须等于解析解 size*(size-1)/2；一旦出现
    /// 竞争丢写或分片边界错误，correctness 会立刻变为 false。
    /// </summary>
    internal static class Program
    {
        /// <summary>程序版本（供 Adapter 做版本识别）。</summary>
        private const string DemoVersion = "1.0.0";

        /// <summary>默认负载规模（与 adapter LoadDimensions 默认值一致）。</summary>
        private const int DefaultSize = 1000000;

        /// <summary>默认并行度（与 adapter LoadDimensions 默认值一致）。</summary>
        private const int DefaultWorkers = 4;

        /// <summary>bench 模式的默认迭代轮数。</summary>
        private const int DefaultBenchIterations = 3;

        /// <summary>
        /// 程序入口。
        /// </summary>
        /// <param name="args">命令行参数（--key=value 形式）。</param>
        /// <returns>进程退出码（0 表示正常输出结果）。</returns>
        private static int Main(string[] args)
        {
            Dictionary<string, string> flags = ParseArgs(args);

            if (flags.ContainsKey("version"))
            {
                Console.Out.WriteLine("csharp-demo " + DemoVersion);
                return 0;
            }

            string mode = GetString(flags, "mode", "once");
            int size = GetInt(flags, "size", DefaultSize);
            int workers = GetInt(flags, "workers", DefaultWorkers);
            int defaultIterations = mode == "bench" ? DefaultBenchIterations : 1;
            int iterations = GetInt(flags, "iterations", defaultIterations);

            if (mode == "serve")
            {
                return Serve(workers);
            }

            Result result = RunWorkload(size, workers, iterations);
            Console.Out.WriteLine(result.ToJson());
            return result.IsOk ? 0 : 1;
        }

        /// <summary>
        /// 解析 `--key=value` / `--flag` 形式的参数（与其它语言 demo 规则一致）。
        /// </summary>
        /// <param name="args">原始命令行参数。</param>
        /// <returns>键值对集合（无值参数值为 "true"）。</returns>
        private static Dictionary<string, string> ParseArgs(string[] args)
        {
            var flags = new Dictionary<string, string>(StringComparer.Ordinal);
            if (args == null)
            {
                return flags;
            }
            foreach (string raw in args)
            {
                if (raw == null || !raw.StartsWith("--", StringComparison.Ordinal))
                {
                    continue;
                }
                string body = raw.Substring(2);
                int eq = body.IndexOf('=');
                if (eq < 0)
                {
                    flags[body] = "true";
                }
                else
                {
                    flags[body.Substring(0, eq)] = body.Substring(eq + 1);
                }
            }
            return flags;
        }

        /// <summary>
        /// 读取字符串参数（缺失时返回默认值）。
        /// </summary>
        /// <param name="flags">参数集合。</param>
        /// <param name="key">参数名。</param>
        /// <param name="fallback">默认值。</param>
        /// <returns>生效值。</returns>
        private static string GetString(Dictionary<string, string> flags, string key, string fallback)
        {
            if (flags.TryGetValue(key, out string? value) && !string.IsNullOrWhiteSpace(value))
            {
                return value.Trim();
            }
            return fallback;
        }

        /// <summary>
        /// 读取正整数参数（非法值一律回退默认值，避免脏参数导致程序崩溃）。
        /// </summary>
        /// <param name="flags">参数集合。</param>
        /// <param name="key">参数名。</param>
        /// <param name="fallback">默认值。</param>
        /// <returns>生效值。</returns>
        private static int GetInt(Dictionary<string, string> flags, string key, int fallback)
        {
            if (flags.TryGetValue(key, out string? value)
                && int.TryParse(value, NumberStyles.Integer, CultureInfo.InvariantCulture, out int parsed)
                && parsed > 0)
            {
                return parsed;
            }
            return fallback;
        }

        /// <summary>
        /// 执行一次完整负载（iterations 轮）并汇总指标。
        /// </summary>
        /// <param name="size">负载规模。</param>
        /// <param name="workers">并行度。</param>
        /// <param name="iterations">迭代轮数。</param>
        /// <returns>结构化结果。</returns>
        private static Result RunWorkload(int size, int workers, int iterations)
        {
            if (size <= 0 || iterations <= 0)
            {
                return Result.Error("size 与 iterations 必须为正整数", workers, size, iterations);
            }

            long allocatedBefore = GC.GetTotalAllocatedBytes(precise: false);
            double cpuBefore = CpuSecondsNow();
            var total = Stopwatch.StartNew();

            long allCorrect = 1;
            long sum = 0;
            double cpuSeconds = 0.0;
            double latencyMs = 0.0;

            for (int i = 0; i < iterations; i++)
            {
                double roundCpuBefore = CpuSecondsNow();
                var roundWatch = Stopwatch.StartNew();
                long roundSum = ParallelSum(size, workers);
                roundWatch.Stop();
                double roundCpuAfter = CpuSecondsNow();

                latencyMs += roundWatch.Elapsed.TotalMilliseconds;
                cpuSeconds += roundCpuAfter - roundCpuBefore;
                sum = roundSum;
                allCorrect &= SumIsCorrect(size, roundSum) ? 1L : 0L;
            }

            total.Stop();

            long allocatedAfter = GC.GetTotalAllocatedBytes(precise: false);
            double cpuAfter = CpuSecondsNow();

            // 进程级 CPU 时间在极端小负载下可能因计时分辨率而略小于逐轮累加值，
            // 取两者较大值，保证指标单调可解释（不会出现「总和小于分项」）。
            double processCpuSeconds = Math.Max(0.0, cpuAfter - cpuBefore);
            double effectiveCpuSeconds = Math.Max(processCpuSeconds, cpuSeconds);

            double elapsedSeconds = total.Elapsed.TotalSeconds;
            double throughput = elapsedSeconds > 0 ? (size * (double)iterations) / elapsedSeconds : 0.0;
            long memoryBytes = Math.Max(0L, allocatedAfter - allocatedBefore);

            return new Result
            {
                IsOk = true,
                Throughput = throughput,
                LatencyMs = latencyMs,
                CpuSeconds = effectiveCpuSeconds,
                MemoryBytes = memoryBytes,
                Checksum = Checksum(sum),
                Correctness = allCorrect == 1,
                Workers = workers,
                Size = size,
                Iterations = iterations,
                GcHeapBytes = GC.GetTotalMemory(forceFullCollection: false),
                AllocatedBytes = memoryBytes,
                GcServer = RuntimeSwitch("System.GC.Server"),
                TieredCompilation = RuntimeSwitch("System.Runtime.TieredCompilation"),
                ErrorMessage = null,
            };
        }

        /// <summary>
        /// 并行求和：把 [0, size) 确定性划分为 workers 个分片，每个分片由一个 Task 求和。
        ///
        /// 分片结果写入独立槽位（partials[w]），因此不存在数据竞争；主线程最后汇总，
        /// 最终结果与调度顺序无关，一定等于解析解。
        /// </summary>
        /// <param name="size">元素个数。</param>
        /// <param name="workers">并行度。</param>
        /// <returns>求和结果。</returns>
        private static long ParallelSum(int size, int workers)
        {
            if (size <= 0)
            {
                return 0L;
            }
            if (workers <= 0)
            {
                workers = 1;
            }
            if (workers > size)
            {
                workers = size;
            }

            int chunk = size / workers;
            var partials = new long[workers];
            var tasks = new Task[workers];
            for (int w = 0; w < workers; w++)
            {
                int index = w;
                int start = w * chunk;
                int end = w == workers - 1 ? size : start + chunk;
                tasks[w] = Task.Run(() =>
                {
                    long local = 0L;
                    for (int i = start; i < end; i++)
                    {
                        local += i;
                    }
                    partials[index] = local;
                });
            }
            Task.WaitAll(tasks);

            long sum = 0L;
            for (int w = 0; w < workers; w++)
            {
                sum += partials[w];
            }
            return sum;
        }

        /// <summary>
        /// 校验求和结果是否等于解析解 size*(size-1)/2。
        /// </summary>
        /// <param name="size">元素个数。</param>
        /// <param name="sum">实际求和结果。</param>
        /// <returns>是否一致。</returns>
        private static bool SumIsCorrect(int size, long sum)
        {
            long expected = (long)size * (size - 1L) / 2L;
            return sum == expected;
        }

        /// <summary>
        /// 计算结果的确定性哈希（SHA-256 前 8 字节的十六进制表示）。
        /// </summary>
        /// <param name="sum">求和结果。</param>
        /// <returns>16 个十六进制字符。</returns>
        private static string Checksum(long sum)
        {
            byte[] hash = SHA256.HashData(Encoding.UTF8.GetBytes(sum.ToString(CultureInfo.InvariantCulture)));
            var sb = new StringBuilder(16);
            for (int i = 0; i < 8; i++)
            {
                sb.Append(hash[i].ToString("x2", CultureInfo.InvariantCulture));
            }
            return sb.ToString();
        }

        /// <summary>
        /// 当前进程累计 CPU 时间（秒，用户态 + 内核态，含所有线程）。
        ///
        /// 优先读 Linux 的 /proc/self/schedstat（首字段是累计在 CPU 上执行的**纳秒**数）：
        /// Process.TotalProcessorTime 在 Linux 上只有 100Hz 分辨率，对小负载恒为 0，
        /// 会让「CPU 时间」这个被优化的指标失去区分度。非 Linux 平台自动回退到
        /// Process.TotalProcessorTime，保证 demo 在任意平台都能跑。
        /// </summary>
        /// <returns>CPU 秒数；读取失败（受限容器）时返回 0。</returns>
        private static double CpuSecondsNow()
        {
            double? schedstat = SchedstatCpuSeconds();
            if (schedstat.HasValue)
            {
                return schedstat.Value;
            }
            return ProcessCpu().TotalSeconds;
        }

        /// <summary>
        /// 从 /proc/self/schedstat 读取累计 CPU 时间（纳秒 → 秒）。
        /// </summary>
        /// <returns>CPU 秒数；文件不存在或格式不符时返回 null（调用方回退其它口径）。</returns>
        private static double? SchedstatCpuSeconds()
        {
            const string path = "/proc/self/schedstat";
            try
            {
                if (!File.Exists(path))
                {
                    return null;
                }
                string content = File.ReadAllText(path);
                string[] parts = content.Split(
                    new[] { ' ', '\t', '\n', '\r' },
                    StringSplitOptions.RemoveEmptyEntries);
                if (parts.Length == 0 || !ulong.TryParse(parts[0], out ulong nanos))
                {
                    return null;
                }
                return nanos / 1e9;
            }
            catch (Exception)
            {
                return null;
            }
        }

        /// <summary>
        /// 读取当前进程累计 CPU 时间（跨平台回退路径，基于 Process.TotalProcessorTime）。
        /// </summary>
        /// <returns>CPU 时间；读取失败（受限容器）时返回 0。</returns>
        private static TimeSpan ProcessCpu()
        {
            try
            {
                using var proc = Process.GetCurrentProcess();
                return proc.TotalProcessorTime;
            }
            catch (Exception)
            {
                return TimeSpan.Zero;
            }
        }

        /// <summary>
        /// 读取 .NET 运行时配置项（供实验验证 runtimeconfig.json 是否真实生效）。
        /// </summary>
        /// <param name="switchName">配置项名称，如 System.GC.Server。</param>
        /// <returns>布尔值；未配置或非布尔时返回 null（JSON 中省略该字段）。</returns>
        private static bool? RuntimeSwitch(string switchName)
        {
            if (AppContext.TryGetSwitch(switchName, out bool enabled))
            {
                return enabled;
            }
            return null;
        }

        /// <summary>
        /// 常驻模式：周期性输出心跳指标，直到收到 SIGINT / SIGTERM（Ctrl+C）。
        /// </summary>
        /// <param name="workers">并行度。</param>
        /// <returns>进程退出码。</returns>
        private static int Serve(int workers)
        {
            Console.Error.WriteLine("csharp-demo " + DemoVersion + " serving with workers=" + workers);
            using var stop = new ManualResetEventSlim(false);
            Console.CancelKeyPress += (_, e) =>
            {
                e.Cancel = true;
                stop.Set();
            };
            AppDomain.CurrentDomain.ProcessExit += (_, _) => stop.Set();
            while (!stop.Wait(1000))
            {
                Console.Out.WriteLine("{\"status\":\"running\",\"workers\":" + workers + "}");
                Console.Out.Flush();
            }
            return 0;
        }

        /// <summary>
        /// 单次负载运行的结构化结果（stdout 单行 JSON，供 csharp-adapter 解析）。
        /// </summary>
        private sealed class Result
        {
            /// <summary>是否成功（决定 status 字段与退出码）。</summary>
            public bool IsOk { get; init; }

            /// <summary>吞吐量（ops/sec）。</summary>
            public double Throughput { get; init; }

            /// <summary>总耗时（毫秒）。</summary>
            public double LatencyMs { get; init; }

            /// <summary>CPU 时间（秒）。</summary>
            public double CpuSeconds { get; init; }

            /// <summary>本次负载的托管分配总量（字节）。</summary>
            public long MemoryBytes { get; init; }

            /// <summary>结果哈希（确定性）。</summary>
            public string Checksum { get; init; } = string.Empty;

            /// <summary>并行结果是否等于解析解。</summary>
            public bool Correctness { get; init; }

            /// <summary>并行度。</summary>
            public int Workers { get; init; }

            /// <summary>负载规模。</summary>
            public int Size { get; init; }

            /// <summary>迭代轮数。</summary>
            public int Iterations { get; init; }

            /// <summary>GC 托管堆大小（.NET 特有指标）。</summary>
            public long GcHeapBytes { get; init; }

            /// <summary>托管分配总量（.NET 特有指标，与 MemoryBytes 同源）。</summary>
            public long AllocatedBytes { get; init; }

            /// <summary>是否启用 Server GC（运行时状态自报，用于验证配置生效）。</summary>
            public bool? GcServer { get; init; }

            /// <summary>是否启用分层编译（运行时状态自报）。</summary>
            public bool? TieredCompilation { get; init; }

            /// <summary>错误信息（status=error 时存在）。</summary>
            public string? ErrorMessage { get; init; }

            /// <summary>
            /// 构造一个失败结果。
            /// </summary>
            /// <param name="message">错误信息。</param>
            /// <param name="workers">并行度。</param>
            /// <param name="size">负载规模。</param>
            /// <param name="iterations">迭代轮数。</param>
            /// <returns>失败结果。</returns>
            public static Result Error(string message, int workers, int size, int iterations)
            {
                return new Result
                {
                    IsOk = false,
                    Workers = workers,
                    Size = size,
                    Iterations = iterations,
                    ErrorMessage = message,
                };
            }

            /// <summary>
            /// 序列化为单行 JSON（手工拼装：字段名与数值格式完全可控，不受序列化器默认值策略影响）。
            /// </summary>
            /// <returns>单行 JSON 字符串。</returns>
            public string ToJson()
            {
                var sb = new StringBuilder(256);
                sb.Append('{');
                AppendString(sb, "status", IsOk ? "ok" : "error");
                sb.Append(',');
                AppendNumber(sb, "throughput", Throughput);
                sb.Append(',');
                AppendNumber(sb, "latency_ms", LatencyMs);
                sb.Append(',');
                AppendNumber(sb, "cpu_seconds", CpuSeconds);
                sb.Append(',');
                sb.Append("\"memory_bytes\":").Append(MemoryBytes.ToString(CultureInfo.InvariantCulture));
                sb.Append(',');
                AppendString(sb, "checksum", Checksum);
                sb.Append(",\"correctness\":").Append(Correctness ? "true" : "false");
                sb.Append(",\"workers\":").Append(Workers.ToString(CultureInfo.InvariantCulture));
                sb.Append(",\"size\":").Append(Size.ToString(CultureInfo.InvariantCulture));
                sb.Append(",\"iterations\":").Append(Iterations.ToString(CultureInfo.InvariantCulture));
                sb.Append(",\"gc_heap_bytes\":").Append(GcHeapBytes.ToString(CultureInfo.InvariantCulture));
                sb.Append(",\"allocated_bytes\":").Append(AllocatedBytes.ToString(CultureInfo.InvariantCulture));
                if (GcServer.HasValue)
                {
                    sb.Append(",\"gc_server\":").Append(GcServer.Value ? "true" : "false");
                }
                if (TieredCompilation.HasValue)
                {
                    sb.Append(",\"tiered_compilation\":").Append(TieredCompilation.Value ? "true" : "false");
                }
                if (!string.IsNullOrEmpty(ErrorMessage))
                {
                    sb.Append(',');
                    AppendString(sb, "error", ErrorMessage!);
                }
                sb.Append('}');
                return sb.ToString();
            }

            /// <summary>
            /// 追加一个字符串字段（含 JSON 转义）。
            /// </summary>
            /// <param name="sb">输出缓冲。</param>
            /// <param name="name">字段名。</param>
            /// <param name="value">字段值。</param>
            private static void AppendString(StringBuilder sb, string name, string value)
            {
                sb.Append('"').Append(name).Append("\":\"");
                foreach (char c in value)
                {
                    switch (c)
                    {
                        case '"':
                            sb.Append("\\\"");
                            break;
                        case '\\':
                            sb.Append("\\\\");
                            break;
                        case '\n':
                            sb.Append("\\n");
                            break;
                        case '\r':
                            sb.Append("\\r");
                            break;
                        case '\t':
                            sb.Append("\\t");
                            break;
                        default:
                            if (c < ' ')
                            {
                                sb.Append("\\u").Append(((int)c).ToString("x4", CultureInfo.InvariantCulture));
                            }
                            else
                            {
                                sb.Append(c);
                            }
                            break;
                    }
                }
                sb.Append('"');
            }

            /// <summary>
            /// 追加一个浮点字段（定点 6 位小数，杜绝科学计数法，保证 Go 侧解析稳定）。
            /// </summary>
            /// <param name="sb">输出缓冲。</param>
            /// <param name="name">字段名。</param>
            /// <param name="value">字段值。</param>
            private static void AppendNumber(StringBuilder sb, string name, double value)
            {
                if (double.IsNaN(value) || double.IsInfinity(value))
                {
                    value = 0.0;
                }
                sb.Append('"').Append(name).Append("\":")
                    .Append(value.ToString("F6", CultureInfo.InvariantCulture));
            }
        }
    }
}
