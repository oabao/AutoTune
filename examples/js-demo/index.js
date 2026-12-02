#!/usr/bin/env node
/**
 * js-demo —— RSI 平台的 JavaScript 示例程序（验证 js-adapter 端到端接入）。
 *
 * 目标：作为一个「可重复、可配置、可验证」的被优化程序，覆盖 js-adapter 的运行链路：
 *   - 参数配置：workers（WORKERS / UV_THREADPOOL_SIZE 环境变量）、size（--size=N）、
 *     rounds（--rounds=N，对应其它语言的 iterations 语义）、mode（--mode=once|bench|serve）。
 *   - 可重复工作负载：把 [0, size) 的整数求和按 worker 数分片并行执行（worker_threads
 *     真并行，不是伪并发），输出确定性 checksum。
 *   - 正确性验证：并行求和结果必须等于解析解 size*(size-1)/2，输出 correctness 布尔。
 *   - 运行指标：throughput（ops/sec）、latency_ms、cpu_seconds（process.cpuUsage，含所有
 *     线程的 CPU 时间）、memory_bytes（峰值 RSS）。
 *   - 版本识别：--version。
 *
 * 标准输出协议（与 examples/go-demo 完全一致，供 js-adapter 解析）：
 *   {"status","throughput","latency_ms","cpu_seconds","memory_bytes","checksum",
 *    "correctness","workers","size","rounds"}
 *
 * serve 模式（常驻服务，供容器化 + 端口探活使用）：
 *   - 监听 0.0.0.0:<port>（默认 8080，--port=N 可改）；
 *   - GET /healthz → 200 {"status":"ok","workers":N}；
 *   - GET /        → 200，body 为一次完整负载的**业务自校验结果**
 *                    {"status","correctness","checksum","workers","size","rounds"}；
 *                    ⚠ 只回确定性字段，不带任何测量值——平台的 serve 探针门禁要求
 *                    「同参数连续两次响应体字节完全相同」，测量值混进来会让候选一个窗口都采不到；
 *   - 其他路径     → 404；
 *   - SIGTERM / SIGINT 优雅退出，退出码 0。
 *
 * 注意：除上述 JSON 之外**不要**向 stdout 打印任何内容（日志一律走 stderr），
 * 否则适配器解析指标时需要额外的容错。
 */

'use strict';

const http = require('http');
const { Worker } = require('worker_threads');
const crypto = require('crypto');

/** 程序版本（供 Adapter 做版本识别）。 */
const VERSION = '1.0.0';

/** 默认参数（与 adapter 的 LoadDimensions 默认值保持一致）。 */
const DEFAULT_SIZE = 1000000;
const DEFAULT_ROUNDS = 3;
const DEFAULT_WORKERS = 4;

/** 合法规模上限：解析解 size*(size-1)/2 必须落在 IEEE-754 安全整数内。 */
const MAX_SIZE = 100000000;

/** serve 模式的默认监听端口（与 adapter 侧声明的 ServeEndpoint 常量保持一致）。 */
const DEFAULT_PORT = 8080;

/**
 * serve 模式的监听地址。
 *
 * 必须是 0.0.0.0 而不是 127.0.0.1：容器内只绑 loopback 时，宿主通过 `docker run -p`
 * 映射进来的连接会被静默丢弃，表现为 `curl: (52) Empty reply from server`
 * （而不是「连接被拒」），排查成本极高。
 */
const SERVE_HOST = '0.0.0.0';

/** 分片求和的 worker 代码（eval 模式执行，避免额外的 worker 文件）。 */
const WORKER_CODE = `
'use strict';
const { parentPort, workerData } = require('worker_threads');
let sum = 0;
for (let i = workerData.start; i < workerData.end; i += 1) {
  sum += i;
}
parentPort.postMessage(sum);
`;

/**
 * 解析 `--key=value` / `--flag` 形式的命令行参数。
 * @param {string[]} argv 命令行参数（不含 node 可执行文件与脚本路径）
 * @returns {{flags: Object<string, string|boolean>, positionals: string[]}}
 */
function parseArgs(argv) {
  const flags = {};
  const positionals = [];
  for (const raw of argv) {
    if (!raw.startsWith('--')) {
      positionals.push(raw);
      continue;
    }
    const body = raw.slice(2);
    const eq = body.indexOf('=');
    if (eq < 0) {
      flags[body] = true;
    } else {
      flags[body.slice(0, eq)] = body.slice(eq + 1);
    }
  }
  return { flags, positionals };
}

/**
 * 从多处来源依次读取一个正整数参数：命令行 > 环境变量 > 默认值。
 * 非法值（非数字 / <=0）一律回退到默认值，保证程序不会因脏参数崩溃。
 * @param {Object<string, string|boolean>} flags 命令行参数
 * @param {string[]} names 候选命令行键名（支持同义键，如 rounds / iterations）
 * @param {number} fallback 默认值
 * @returns {number}
 */
function positiveInt(flags, names, fallback) {
  for (const name of names) {
    const raw = flags[name];
    if (raw === undefined || raw === true) {
      continue;
    }
    const n = Number.parseInt(String(raw), 10);
    if (Number.isFinite(n) && n > 0) {
      return n;
    }
  }
  return fallback;
}

/**
 * 读取环境变量中的正整数（缺失或非法返回 0）。
 * @param {string} key 环境变量名
 * @returns {number} 解析结果（0 表示未设置）
 */
function envPositiveInt(key) {
  const raw = process.env[key];
  if (raw === undefined || raw === '') {
    return 0;
  }
  const n = Number.parseInt(String(raw).trim(), 10);
  return Number.isFinite(n) && n > 0 ? n : 0;
}

/**
 * 把 [0, size) 划分为 workers 个不重叠区间（确定性划分：与调度顺序无关）。
 * @param {number} size 元素个数
 * @param {number} workers 期望的并行度
 * @returns {Array<{start: number, end: number}>} 分片列表
 */
function planChunks(size, workers) {
  const effective = Math.max(1, Math.min(workers, size));
  const chunk = Math.floor(size / effective);
  const chunks = [];
  for (let w = 0; w < effective; w += 1) {
    const start = w * chunk;
    const end = w === effective - 1 ? size : start + chunk;
    chunks.push({ start, end });
  }
  return chunks;
}

/**
 * 单分片求和（同步实现，作为 worker 不可用时的降级路径）。
 * @param {{start: number, end: number}} chunk 分片区间
 * @returns {number} 分片和
 */
function sumChunkSync(chunk) {
  let sum = 0;
  for (let i = chunk.start; i < chunk.end; i += 1) {
    sum += i;
  }
  return sum;
}

/**
 * 并行求和：每个分片交给一个 worker_thread 计算，主线程汇总。
 *
 * 为什么用真正的 worker_threads 而不是 Promise 伪并发：js-adapter 的调优维度是
 * 「worker 数」，只有真并行时该参数才会实际影响 cpu_seconds 与 latency_ms，
 * 否则参数调优实验会得到全零收益的假结论。
 *
 * @param {number} size 元素个数
 * @param {number} workers 并行度
 * @returns {Promise<number>} 求和结果
 */
async function parallelSum(size, workers) {
  const chunks = planChunks(size, workers);
  if (chunks.length === 1) {
    return sumChunkSync(chunks[0]);
  }
  let results;
  try {
    results = await Promise.all(
      chunks.map(
        (chunk) =>
          new Promise((resolve, reject) => {
            const worker = new Worker(WORKER_CODE, { eval: true, workerData: chunk });
            worker.once('message', (value) => resolve(Number(value)));
            worker.once('error', reject);
            worker.once('exit', (code) => {
              if (code !== 0) {
                reject(new Error(`worker 退出码非 0: ${code}`));
              }
            });
          })
      )
    );
  } catch (err) {
    // worker_threads 不可用（极端裁剪的 Node 构建）时降级为同步求和：
    // 正确性校验仍然有效，只是失去并行加速。
    process.stderr.write(`js-demo: worker_threads 不可用，降级为同步求和: ${err.message}\n`);
    return chunks.reduce((acc, chunk) => acc + sumChunkSync(chunk), 0);
  }
  return results.reduce((acc, value) => acc + value, 0);
}

/**
 * 计算结果的确定性哈希（sha256 前 16 个十六进制字符）。
 * @param {number} sum 求和结果
 * @returns {string} checksum
 */
function checksumOf(sum) {
  return crypto.createHash('sha256').update(String(sum), 'utf8').digest('hex').slice(0, 16);
}

/**
 * 当前进程的累计 CPU 时间（微秒），含所有线程。
 * @returns {number} 微秒
 */
function cpuMicros() {
  const usage = process.cpuUsage();
  return usage.user + usage.system;
}

/**
 * 执行一轮负载并返回本轮指标。
 * @param {number} size 负载规模
 * @param {number} workers 并行度
 * @returns {Promise<Object>} 单轮结果
 */
async function runRound(size, workers) {
  const cpuBefore = cpuMicros();
  const startedAt = process.hrtime.bigint();
  const sum = await parallelSum(size, workers);
  const elapsedNs = Number(process.hrtime.bigint() - startedAt);
  const cpuMicrosUsed = cpuMicros() - cpuBefore;
  const expected = (size * (size - 1)) / 2;
  return {
    sum,
    latencyMs: elapsedNs / 1e6,
    cpuSeconds: cpuMicrosUsed / 1e6,
    correct: sum === expected && Number.isFinite(expected),
  };
}

/**
 * 执行一次完整负载（rounds 轮）并汇总为协议的 JSON 结果。
 * @param {number} size 负载规模
 * @param {number} workers 并行度
 * @param {number} rounds 轮数
 * @returns {Promise<Object>} 结果对象
 */
async function runWorkload(size, workers, rounds) {
  if (size <= 0 || size > MAX_SIZE) {
    return {
      status: 'error',
      throughput: 0,
      latency_ms: 0,
      cpu_seconds: 0,
      memory_bytes: 0,
      checksum: '',
      correctness: false,
      workers,
      size,
      rounds,
      error: `size 必须在 1..${MAX_SIZE} 之间，实际 ${size}`,
    };
  }

  const before = process.memoryUsage();
  let totalLatencyMs = 0;
  let totalCpuSeconds = 0;
  let allCorrect = true;
  let lastSum = 0;
  let peakRss = before.rss;

  for (let round = 0; round < rounds; round += 1) {
    const r = await runRound(size, workers);
    totalLatencyMs += r.latencyMs;
    totalCpuSeconds += r.cpuSeconds;
    allCorrect = allCorrect && r.correct;
    lastSum = r.sum;
    const after = process.memoryUsage();
    peakRss = Math.max(peakRss, after.rss);
  }

  const totalSeconds = totalLatencyMs / 1000;
  return {
    status: 'ok',
    throughput: totalSeconds > 0 ? (size * rounds) / totalSeconds : 0,
    latency_ms: totalLatencyMs,
    cpu_seconds: totalCpuSeconds,
    // memory_bytes 取「峰值 RSS」口径：Node 的堆分配会被 GC 回收，
    // 用 heapUsed 增量会和 --max-old-space-size 调优方向相反，RSS 更可解释。
    memory_bytes: peakRss,
    checksum: checksumOf(lastSum),
    correctness: allCorrect,
    workers,
    size,
    rounds,
    heap_used_bytes: process.memoryUsage().heapUsed,
  };
}

/**
 * 写一个 JSON 响应（显式设置 Content-Length，避免 chunked 影响探活与 curl 行为）。
 * @param {import('http').ServerResponse} res 响应对象
 * @param {number} statusCode HTTP 状态码
 * @param {Object} payload 响应体
 * @returns {void}
 */
function writeJSON(res, statusCode, payload) {
  const body = `${JSON.stringify(payload)}\n`;
  res.writeHead(statusCode, {
    'Content-Type': 'application/json; charset=utf-8',
    'Content-Length': Buffer.byteLength(body),
    'Cache-Control': 'no-store',
  });
  res.end(body);
}

/**
 * 把异常包装成与正常结果同构的错误对象（字段保持一致，便于客户端统一处理）。
 * @param {unknown} err 异常
 * @param {number} workers 并行度
 * @param {number} size 负载规模
 * @param {number} rounds 轮数
 * @returns {Object} 错误结果对象
 */
function workloadError(err, workers, size, rounds) {
  return {
    status: 'error',
    throughput: 0,
    latency_ms: 0,
    cpu_seconds: 0,
    memory_bytes: 0,
    checksum: '',
    correctness: false,
    workers,
    size,
    rounds,
    error: String(err && err.message ? err.message : err),
  };
}

/**
 * 构造 serve 模式的 HTTP 请求处理器。
 *
 * 路由：
 *   GET /healthz → 200 {"status":"ok","workers":N}
 *   GET /        → 200，一次完整负载的**业务自校验结果**（见下）
 *   其他路径     → 404
 *
 * ★ GET / 只回确定性字段，绝不回测量值。理由：serve 评测把 GET / 当作业务探针，
 * 而平台的探针门禁要求「同参数连续两次请求的响应体**字节完全相同**」
 * （serve-eval-design.md F-补3 第 2 条 + adapter.LoadDriver 的强制契约）。
 * throughput / latency_ms / cpu_seconds / memory_bytes / heap_used_bytes 每次都变，
 * 一旦混进响应体，两次 body 必然不同 ⇒ 正确性判据失败 ⇒ 候选一个采样窗口都跑不到。
 * 测量值走 once / bench 模式的 stdout（那才是它们的通道），或由平台的独立压测客户端产出。
 *
 * @param {number} size 负载规模
 * @param {number} workers 并行度
 * @param {number} rounds 轮数
 * @returns {(req: import('http').IncomingMessage, res: import('http').ServerResponse) => void}
 */
function serveHandler(size, workers, rounds) {
  return (req, res) => {
    const path = (req.url || '/').split('?')[0];
    if (req.method !== 'GET' && req.method !== 'HEAD') {
      writeJSON(res, 405, { status: 'error', error: `不支持的方法 ${req.method}` });
      return;
    }
    if (path === '/healthz') {
      writeJSON(res, 200, { status: 'ok', workers });
      return;
    }
    if (path === '/') {
      // 每次请求都真跑一次完整负载：checksum 由确定性求和得出，correctness 由解析解比对得出，
      // 多次请求必须逐字节一致——这正是「端口通但服务不是空壳」的判据。
      runWorkload(size, workers, rounds).then(
        (result) =>
          writeJSON(res, result.status === 'ok' ? 200 : 500, {
            status: result.status,
            correctness: result.correctness,
            checksum: result.checksum,
            workers: result.workers,
            size: result.size,
            rounds: result.rounds,
            // error 只在失败分支出现（成功时是 undefined，JSON.stringify 会省略该键），
            // 因此不影响成功响应体的确定性。
            error: result.error,
          }),
        (err) => writeJSON(res, 500, workloadError(err, workers, size, rounds))
      );
      return;
    }
    writeJSON(res, 404, { status: 'error', error: `未找到路径 ${path}` });
  };
}

/**
 * serve 模式：在 0.0.0.0:<port> 上提供 HTTP 接口，直到收到 SIGINT / SIGTERM。
 * @param {number} workers 并行度
 * @param {number} port 监听端口
 * @param {number} size 负载规模
 * @param {number} rounds 轮数
 * @returns {Promise<void>} 服务关闭后 resolve
 */
function serve(workers, port, size, rounds) {
  return new Promise((resolve, reject) => {
    const server = http.createServer(serveHandler(size, workers, rounds));
    let closing = false;
    const shutdown = (signal) => {
      if (closing) {
        return;
      }
      closing = true;
      process.stderr.write(`js-demo: 收到 ${signal}，正在关闭 HTTP 服务\n`);
      // 主动断开 keep-alive 空闲连接：只调 close() 时进程会一直挂到连接超时。
      if (typeof server.closeAllConnections === 'function') {
        server.closeAllConnections();
      }
      server.close(() => resolve());
    };
    server.once('error', reject);
    server.listen(port, SERVE_HOST, () => {
      const addr = server.address();
      const actualPort = addr && typeof addr === 'object' ? addr.port : port;
      // 监听信息走 stderr：stdout 只留给协议 JSON。
      process.stderr.write(
        `js-demo ${VERSION} serving on http://${SERVE_HOST}:${actualPort} ` +
          `(workers=${workers}, size=${size}, rounds=${rounds})\n`
      );
      process.once('SIGINT', () => shutdown('SIGINT'));
      process.once('SIGTERM', () => shutdown('SIGTERM'));
    });
  });
}

/**
 * 输出单行 JSON 结果（协议唯一输出通道）。
 * @param {Object} result 结果对象
 */
function emit(result) {
  process.stdout.write(`${JSON.stringify(result)}\n`);
}

/**
 * 程序入口。
 * @returns {Promise<void>}
 */
async function main() {
  const { flags } = parseArgs(process.argv.slice(2));

  if (flags.version === true || flags.version === 'true') {
    process.stdout.write(`js-demo ${VERSION}\n`);
    return;
  }

  const mode = typeof flags.mode === 'string' ? flags.mode : 'once';
  const size = positiveInt(flags, ['size'], DEFAULT_SIZE);
  const rounds = positiveInt(flags, ['rounds', 'iterations'], DEFAULT_ROUNDS);
  // workers 优先命令行，其次 WORKERS（js-adapter 注入的约定变量），
  // 再次 UV_THREADPOOL_SIZE（libuv 线程池，同一并发语义），最后默认值。
  const workers =
    positiveInt(flags, ['workers'], 0) ||
    envPositiveInt('WORKERS') ||
    envPositiveInt('UV_THREADPOOL_SIZE') ||
    DEFAULT_WORKERS;

  if (mode === 'serve') {
    // 端口来源：--port=N > PORT 环境变量 > 默认 8080（与 adapter 的 ServeEndpoint 一致）。
    const port = positiveInt(flags, ['port'], 0) || envPositiveInt('PORT') || DEFAULT_PORT;
    await serve(workers, port, size, rounds);
    return;
  }

  emit(await runWorkload(size, workers, rounds));
}

main().catch((err) => {
  process.stderr.write(`js-demo 运行失败: ${err && err.stack ? err.stack : err}\n`);
  emit({
    status: 'error',
    throughput: 0,
    latency_ms: 0,
    cpu_seconds: 0,
    memory_bytes: 0,
    checksum: '',
    correctness: false,
    workers: 0,
    size: 0,
    rounds: 0,
    error: String(err && err.message ? err.message : err),
  });
  process.exitCode = 1;
});
