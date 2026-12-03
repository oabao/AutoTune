'use strict';
/**
 * RSI 平台的「Node 运行时证据探针」（rsi-probe）。
 *
 * ============================ 为什么是这样一个文件 ============================
 *
 * 平台的硬约束是「采集证据时绝不修改被测程序源码」——优化必须由模型自己完成，
 * 平台连「为了看到真相」都不许改一行代码。因此探针不是被 import 进程序，而是通过命令行
 * `--require <本文件>` 在**进程启动早期**注入：`--require` 是 Node 自带的模块预加载机制，
 * 写在启动参数里，被测程序完全无感。
 *
 * 主线程采集不需要碰 worker 一行代码：`new Worker(...)` 的所有生命周期事件（online /
 * message / exit）都在**父进程**侧可观测，因此「建一个 worker 多久、它多久才吐出第一个结果」
 * 完全可以从父进程测出来。这正是 `node --cpu-prof` 看不到的那部分（它只采主线程 CPU 时间，
 * 而线程创建的开销大半是等待，不是 CPU）。
 *
 * ====================== 为什么默认**不**往 worker 里注入 ======================
 *
 * 实测（本机 macOS arm64 / node v22.23.4 / js-demo workers=4 rounds=5）：
 *
 *   不注入           latency_ms ≈ 110~128
 *   --require 空文件 latency_ms ≈ 236~255   ← 仅「worker 内部预加载一个模块」就翻倍
 *   注入后从子线程 execArgv 摘掉自己  latency_ms ≈ 107~139   ← 回到基线
 *
 * 也就是说，`--require` 在每个新 worker 里要花 ~6ms 的模块装载，而 worker 的启动总开销
 * 本身只有 ~40ms —— 观测行为会把被观测对象放大一倍以上。因此：
 *
 *   - 默认（RSI_PROBE_WORKER_PROFILE != "1"）：主线程在构造 Worker 时把自己注入的
 *     `--require` 从子线程 execArgv 里**精确摘掉**（只摘本文件那一条，程序自己的
 *     execArgv 原样保留），保证「测出来的数不因观测而变大」；
 *   - 显式开启（RSI_PROBE_WORKER_PROFILE=1）：保留注入，额外采集 worker **线程内部**的
 *     CPU profile。这一运行的自身开销由上层用「同一负载两次运行的墙钟差」单独测量并披露，
 *     绝不用它去证明「谁慢」（它的绝对值被探针抬高了）。
 *
 * 采集纪律（保证采集不成为新的失真来源）：
 *   - 任何一步失败都只写 stderr，绝不抛出、绝不改退出码（被观测程序的行为优先）；
 *   - 定时采样器 `unref()`：探针的存在不能让进程多活哪怕一毫秒；
 *   - 只记录客观观测值（时刻、时长、计数、采样命中），不做任何归因或建议。
 *
 * ================================ 采集什么 ================================
 *
 * 主线程：
 *   1. `workers`：每次 Worker 构造的墙钟时刻序列 —— 构造耗时 / online / 首条消息 / exit，
 *      以及「调用构造 → 子线程第一行 JS 开始执行」的空档（仅注入模式下可测）；
 *   2. `timeline`：固定间隔的 (墙钟, 进程 CPU, 事件循环活跃时长, RSS) 采样；
 *   3. `eventLoop`：主线程 active / idle 总时长 —— 「在算 vs 在等」的直接读数；
 *   4. `resourceUsage`：进程级资源用量，含自愿/非自愿上下文切换次数。
 * worker 线程（仅注入模式，每个 worker 一份）：
 *   5. 用 inspector 采样本线程 CPU profile。**不能用 v8.startProfiling**——实测它在
 *      worker 里不存在（`v8.startProfiling is not a function`），只有主线程有。
 *
 * 输出：
 *   - 主线程：`$RSI_PROBE_OUT`（JSON）
 *   - worker：`$RSI_PROBE_OUT.<threadId>.worker.json`（JSON，内含 inspector profile）
 */

const fs = require('fs');
const path = require('path');
const workerThreads = require('worker_threads');

/** 主线程时间线采样间隔（毫秒）。可用 RSI_PROBE_INTERVAL_MS 覆盖。 */
const SAMPLE_INTERVAL_MS = Math.max(0.5, Number(process.env.RSI_PROBE_INTERVAL_MS) || 2);

/** 输出路径（为空时主线程不落盘，但打点仍然进行：上层可能只要事件流）。 */
const OUT = process.env.RSI_PROBE_OUT || '';

/** 是否保留注入到 worker 的探针（会抬高 worker 启动开销，见文件头实测数据）。 */
const WORKER_PROFILE = process.env.RSI_PROBE_WORKER_PROFILE === '1';

/**
 * 探针模块自身的真实路径：用于从子线程 execArgv 里精确摘掉「我这一条」。
 *
 * 必须用 realpath 而不是 path.resolve：Node 加载模块时会对文件名做 realpath，
 * 而命令行里的 `--require` 参数是用户原样写的那串。macOS 上 `/tmp` 是
 * `/private/tmp` 的软链，两者字符串不相等 —— 直接比字符串会「看起来匹配不上」，
 * 结果是静默地不摘除，探针照样注入子线程，把 worker 启动开销抬高 6ms/个。
 * （这个坑正是被 TestProbeDoesNotLeakIntoWorkerByDefault 抓出来的。）
 */
const SELF = realPathOf(__filename);

/** realPathOf 返回 p 的真实路径（不存在时退回 path.resolve）。 */
function realPathOf(p) {
  try {
    return fs.realpathSync(p);
  } catch (e) {
    return path.resolve(p);
  }
}

/** 探针自身的起点（用于所有相对时刻）；放在模块最顶部尽可能早。 */
const T0 = Number(process.hrtime.bigint()) / 1e6;

/** 日志通道固定走 stderr：stdout 是被测程序的协议通道，探针绝不占用。 */
function log(msg) {
  try {
    process.stderr.write('[rsi-probe] ' + msg + '\n');
  } catch (e) {
    /* stderr 都写不了就只能放弃，绝不能因为日志失败影响被测程序 */
  }
}

/** 执行 fn 并把异常压成一条 stderr 日志；返回 fn 的结果或 undefined。 */
function safe(fn, label) {
  try {
    return fn();
  } catch (e) {
    log(label + ' 失败（已忽略）: ' + (e && e.message ? e.message : e));
    return undefined;
  }
}

/** 当前单调时刻（毫秒）。hrtime 在同一进程的所有线程间共享时基，可跨线程对齐。 */
function nowMs() {
  return Number(process.hrtime.bigint()) / 1e6;
}

/** 保留 3 位小数，避免 JSON 里出现一长串浮点噪声。 */
function round3(n) {
  return Math.round(n * 1000) / 1000;
}

/** 把 Worker 的第一个入参压成可读的短标识（eval 模式没有文件名）。 */
function scriptHint(filename, options) {
  if (options && options.eval) {
    return '<eval>';
  }
  if (typeof filename === 'string') {
    return path.basename(filename);
  }
  if (filename && typeof filename.href === 'string') {
    return path.basename(filename.href);
  }
  return '<unknown>';
}

/** 事件循环利用率快照；老版本 Node 或异常环境下返回 null。 */
function eluOf(previous) {
  if (typeof performance.eventLoopUtilization !== 'function') {
    return null;
  }
  return safe(() => performance.eventLoopUtilization(previous), 'eventLoopUtilization');
}

// ---------------------------------------------------------------------------
// worker 线程分支：本线程自己 profile 自己（仅在注入模式）
// ---------------------------------------------------------------------------
function runInWorker() {
  if (!OUT) {
    return;
  }
  const preloadAtEpochMs = Date.now();
  const bootAt = nowMs();
  const eluBase = eluOf();
  const inspector = safe(() => require('inspector'), 'require(inspector)');

  let session = null;
  let profiling = false;
  if (inspector) {
    session = safe(() => new inspector.Session(), 'new inspector.Session');
    if (session) {
      safe(() => {
        session.connect();
        session.post('Profiler.enable');
        session.post('Profiler.start');
        profiling = true;
      }, 'worker 开启 inspector 采样');
    }
  }

  const file = OUT + '.' + workerThreads.threadId + '.worker.json';
  let finished = false;

  // beforeExit 是 worker 里唯一能在「脚本已跑完、事件循环将空」时做异步收尾的钩子。
  // 必须自己加 finished 闸门：收尾过程（Profiler.stop 回调）会重新激活事件循环，
  // 否则 beforeExit 会被反复触发，把同一个 worker 采成几十份垃圾数据。
  process.on('beforeExit', () => {
    if (finished) {
      return;
    }
    finished = true;
    const wallMs = round3(nowMs() - bootAt);
    const elu = eluOf(eluBase);
    const emit = (profile) => {
      const samples = profile && Array.isArray(profile.samples) ? profile.samples : [];
      const spanUs = profile ? Math.max(0, profile.endTime - profile.startTime) : 0;
      safe(
        () =>
          fs.writeFileSync(
            file,
            JSON.stringify({
              schema: 'rsi.js-runtime-evidence.worker/1',
              threadId: workerThreads.threadId,
              preloadAtEpochMs: preloadAtEpochMs,
              wallMs: wallMs,
              eventLoop: elu
                ? { activeMs: round3(elu.active), idleMs: round3(elu.idle), utilization: round3(elu.utilization) }
                : null,
              profiling: !!profile,
              sampleCount: samples.length,
              avgSampleSpacingMs: samples.length > 0 ? round3(spanUs / samples.length / 1000) : 0,
              profile: profile || null,
            })
          ),
        '写 worker profile'
      );
      if (session) {
        safe(() => session.disconnect(), 'worker session.disconnect');
      }
    };
    if (profiling && session) {
      safe(() => session.post('Profiler.stop', (err, res) => emit(err ? null : res.profile)), 'worker Profiler.stop');
      return;
    }
    emit(null);
  });
}

// ---------------------------------------------------------------------------
// 主线程分支：Worker 生命周期打点 + 时间线采样 + 退出时落盘
// ---------------------------------------------------------------------------
function runInMain() {
  const workers = [];
  let seq = 0;

  installWorkerProbe(workers, () => ++seq);

  const eluBase = eluOf();
  let eluPrev = eluBase;
  const timeline = [];
  let cpuPrev = process.cpuUsage();
  let rssPeak = process.memoryUsage().rss;

  // ★ 定时采样回调必须是**具名函数**，而且名字要能被归因侧精确识别。
  //   原因：这个回调会真实占用主线程 CPU（每 2ms 调一次 cpuUsage/memoryUsage/ELU），
  //   在 CPU profile 里表现为 processTimers 下的一大片帧。若不识别，诊断文件会把它
  //   报成「程序的热点」——自己制造噪声再自己报告，比不报告更糟。
  //   归因侧对这个名字的子树的处理是「整棵剔除」（见 cpuprofile.go 的 isProbeOverhead）。
  const sampleTick = function rsiProbeSampleTick() {
    safe(() => {
      const at = nowMs();
      const cpu = process.cpuUsage(cpuPrev);
      cpuPrev = process.cpuUsage();
      const eluNow = eluOf(eluPrev);
      eluPrev = eluNow || eluPrev;
      const mem = process.memoryUsage();
      if (mem.rss > rssPeak) {
        rssPeak = mem.rss;
      }
      timeline.push({
        tMs: round3(at - T0),
        cpuUserMs: round3(cpu.user / 1000),
        cpuSystemMs: round3(cpu.system / 1000),
        eluActiveMs: eluNow ? round3(eluNow.active) : null,
        eluIdleMs: eluNow ? round3(eluNow.idle) : null,
        rssBytes: mem.rss,
      });
    }, '时间线采样');
  };
  const timer = setInterval(sampleTick, SAMPLE_INTERVAL_MS);
  // ★ unref：定时器不能替被测程序「续命」。少了这一行，一个本该 1ms 退出的程序
  //   会被探针拖住，采集行为本身改变了被采集的对象。
  if (typeof timer.unref === 'function') {
    timer.unref();
  }

  process.on('exit', () => {
    safe(() => {
      clearInterval(timer);
      const wallMs = round3(nowMs() - T0);
      const cpu = process.cpuUsage();
      const elu = eluOf(eluBase);
      const ru = safe(() => process.resourceUsage(), 'process.resourceUsage');
      const mem = process.memoryUsage();
      const report = {
        schema: 'rsi.js-runtime-evidence/1',
        probeVersion: '1',
        generatedAt: new Date().toISOString(),
        node: process.version,
        platform: process.platform + '-' + process.arch,
        pid: process.pid,
        entry: process.argv[1] || '',
        args: process.argv.slice(2),
        execArgv: process.execArgv,
        // 自描述：读报告的人必须能知道「这份数据的采集方式」，否则无法判断可信度。
        probe: {
          sampleIntervalMs: SAMPLE_INTERVAL_MS,
          workerInjection: WORKER_PROFILE,
          selfPath: SELF,
        },
        total: {
          wallMs: wallMs,
          cpuUserMs: round3(cpu.user / 1000),
          cpuSystemMs: round3(cpu.system / 1000),
          cpuTotalMs: round3((cpu.user + cpu.system) / 1000),
          cpuPerWall: wallMs > 0 ? round3((cpu.user + cpu.system) / 1000 / wallMs) : 0,
          rssPeakBytes: rssPeak > mem.rss ? rssPeak : mem.rss,
          heapUsedBytes: mem.heapUsed,
        },
        // 主线程事件循环利用率：active 是「主线程真的在跑 JS」的时长，
        // idle 是「主线程空转等异步结果」的时长 —— 两者的比例就是「在算 vs 在等」。
        eventLoop: elu
          ? { activeMs: round3(elu.active), idleMs: round3(elu.idle), utilization: round3(elu.utilization) }
          : null,
        resourceUsage: ru
          ? {
              maxRssKb: ru.maxRSS,
              voluntaryContextSwitches: ru.voluntaryContextSwitches,
              involuntaryContextSwitches: ru.involuntaryContextSwitches,
              fsRead: ru.fsRead,
              fsWrite: ru.fsWrite,
              signalCount: ru.signalCount,
            }
          : null,
        workers: workers,
        timeline: timeline,
      };
      if (OUT) {
        fs.writeFileSync(OUT, JSON.stringify(report));
      }
    }, '主线程证据落盘');
  });
}

/**
 * 从子线程 execArgv 里精确摘掉「本探针自己的 --require 及其参数」。
 *
 * 只删 value === 本文件路径 的那一对，程序自己声明的其它 execArgv（--max-old-space-size 等）
 * 逐项保留 —— 这是「不干扰被测程序」与「不干扰我们的观测」两条约束的交点：
 *   - 保留：子线程会加载探针 → worker 启动被抬高 6ms/个 → 测出来的启动开销是假的；
 *   - 全清空：会连带删掉程序自己的 V8 参数 → 被测程序的运行条件被改变。
 */
function stripSelfFromExecArgv(argv) {
  const out = [];
  for (let i = 0; i < argv.length; i += 1) {
    const arg = argv[i];
    if ((arg === '--require' || arg === '-r') && i + 1 < argv.length) {
      if (realPathOf(argv[i + 1]) === SELF) {
        i += 1; // 连同参数一起跳过
        continue;
      }
      out.push(arg, argv[i + 1]);
      i += 1;
      continue;
    }
    // 支持 --require=/abs/path 形式
    const eq = arg.indexOf('=');
    if ((arg.startsWith('--require=') || arg.startsWith('-r=')) && eq > 0) {
      if (realPathOf(arg.slice(eq + 1)) === SELF) {
        continue;
      }
    }
    out.push(arg);
  }
  return out;
}

/**
 * 把 worker_threads.Worker 换成「带打点」的子类。
 *
 * 这是探针对被测程序**唯一**的侵入点，且只读不改语义：子类只是在 super() 之后挂几个
 * 一次性监听器记录时刻；构造参数、返回值、事件语义、错误传播与原生完全一致。
 *
 * 为什么拦 worker_threads 模块而不是别的：`new Worker(...)` 是所有 Node 程序创建线程的
 * 唯一公共入口（含 eval 模式的匿名 worker），拦它等价于「观测这一层 API 的使用情况」，
 * 与具体业务代码无关 —— 换成任何一个用 worker_threads 的程序，采集逻辑都不用改。
 */
function installWorkerProbe(sink, nextSeq) {
  const RealWorker = workerThreads.Worker;
  if (typeof RealWorker !== 'function') {
    return;
  }

  class RsiProbedWorker extends RealWorker {
    constructor(filename, options) {
      const ctorAt = nowMs();
      const ctorAtEpochMs = Date.now();
      // 非注入模式下把 options 浅拷贝一份并改写 execArgv；其余情况原样透传，
      // 保证「不需要摘除时连 options 对象都不碰」。
      let passed = options;
      if (!WORKER_PROFILE) {
        passed = Object.assign({}, options || {});
        passed.execArgv = stripSelfFromExecArgv(process.execArgv);
      }
      super(filename, passed);
      const ctorEnd = nowMs();
      const rec = {
        seq: nextSeq(),
        threadId: this.threadId,
        eval: !!(options && options.eval),
        script: scriptHint(filename, options),
        startAtMs: round3(ctorAt - T0),
        ctorAtEpochMs: ctorAtEpochMs,
        ctorMs: round3(ctorEnd - ctorAt),
        onlineMs: null,
        firstMessageMs: null,
        exitMs: null,
        exitCode: null,
      };
      sink.push(rec);
      // once 而不是 on：既避免长期持有监听器，也保证记录的是「第一次」。
      this.once('online', () => {
        rec.onlineMs = round3(nowMs() - ctorAt);
      });
      this.once('message', () => {
        if (rec.firstMessageMs === null) {
          rec.firstMessageMs = round3(nowMs() - ctorAt);
        }
      });
      this.once('exit', (code) => {
        rec.exitMs = round3(nowMs() - ctorAt);
        rec.exitCode = code;
      });
    }
  }

  // 首选直接改写模块导出（实测可写，最简单也最快）；
  // 若某些 Node 版本把导出冻结了，则退化为 Module._load 钩子。
  workerThreads.Worker = RsiProbedWorker;
  if (workerThreads.Worker !== RsiProbedWorker) {
    const Module = require('module');
    const originalLoad = Module._load;
    Module._load = function (request, parent, isMain) {
      const exported = originalLoad.apply(this, arguments);
      if (
        (request === 'worker_threads' || request === 'node:worker_threads') &&
        exported &&
        exported.Worker === RealWorker
      ) {
        exported.Worker = RsiProbedWorker;
      }
      return exported;
    };
  }
}

// ---------------------------------------------------------------------------
// 入口
// ---------------------------------------------------------------------------
if (workerThreads.isMainThread) {
  runInMain();
} else if (WORKER_PROFILE) {
  runInWorker();
}
