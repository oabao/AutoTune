# RSI Platform · 通用程序自动调优 Demo

递归自我改进与通用程序自动调优平台（RSI Platform）的**可运行单机 Demo**。

Demo 真实还原核心闭环：

```
接入程序 -> 建立基线 -> 参数搜索 -> 生成候选 -> 执行实验(真实运行目标程序)
        -> 正确性验证(优先) -> 硬约束检查 -> 多目标 Pareto 评价 -> 结果交付对比
```

体现的核心原则：

1. **正确性优先于性能**：正确性验证是强制门禁，正确性失败的候选直接淘汰（INVALID）。
2. **硬约束优先**：性能约束（吞吐/延迟/错误率）不满足直接判不可行（INFEASIBLE）。
3. **多目标 Pareto**：不把 CPU 和内存压成单一加权分数，保留 Pareto 前沿让用户选择。
4. **实验驱动**：优化结论全部来自真实实验结果，而非 AI 推测。
5. **参数来自真实元数据**：参数合法范围来自 Adapter 声明的 schema，不凭空猜测。
6. **任意程序接入**：通过 Adapter 抽象接入不同程序类型。

## 运行

要求：Python 3.13（仅使用标准库，零第三方依赖）。

```bash
python3 demo/main.py
```

启动后：

- 优化任务在后台线程自动开始；
- Web 服务监听 `http://127.0.0.1:8000`；
- 浏览器打开上面的地址即可看到「优化工作台」，实时刷新进度。

可选参数：

```bash
python3 demo/main.py --port 8000 --program http_service --max-experiments 20 --repetitions 3
```

- `--program`：`data_processor`（数据处理程序）或 `http_service`（模拟 HTTP 服务）。
- `--max-experiments`：候选实验预算。
- `--repetitions`：每个候选的重复轮数（取中位数）。

前端 ECharts 通过 CDN 引入（需联网）；若 CDN 加载失败，页面会提示但不会崩溃，其余功能仍可用。

## 目录结构

```
demo/
├── README.md
├── main.py                        # 入口：启动引擎 + Web 服务
├── rsi/                           # RSI 核心引擎（纯标准库）
│   ├── models.py                  # 数据模型与状态机枚举
│   ├── goal.py                    # Goal Manager（目标/约束/预算）
│   ├── search.py                  # Search Engine（采样/约束校验/去重）
│   ├── candidate.py               # Candidate Manager
│   ├── experiment.py              # Experiment Manager + Worker（真实执行+指标采集）
│   ├── evaluator.py               # Evaluator（正确性->约束->性能->统计->Pareto）
│   ├── task.py                    # Task 状态机 + 活动日志
│   └── engine.py                  # 编排整个闭环
├── adapters/                      # 程序接入 Adapter
│   ├── base.py                    # Adapter 抽象基类 + ParameterSchema + CorrectnessContract
│   ├── data_processor.py
│   └── http_service.py
├── targets/                       # 两个真实可执行的目标程序
│   ├── data_processor.py
│   └── http_service.py
└── web/                           # 前端工作台
    ├── server.py                  # http.server 的 REST API + 静态文件服务
    └── static/
        ├── index.html
        ├── app.js
        └── style.css
```

## 两个目标程序

### data_processor.py（数据处理程序）

- CPU + 内存敏感：固定种子生成 60 万个整数，分块排序 + k 路归并 + 分批聚合 + 校验和。
- 参数：`worker_threads`(1~8)、`batch_size`(100~5000)、`buffer_size`(MB, 1~16)。
- 正确性契约：固定种子下 `checksum` 唯一确定。
- 目标：minimize `cpu_time` 与 `peak_rss_kb`。

### http_service.py（模拟 HTTP 服务）

- 吞吐/延迟约束：固定种子生成 2 万个合成请求，有界队列 + 线程池并发处理。
- 参数：`worker_threads`(1~8)、`queue_size`(10~1000)、`cache_size`(MB, 1~32)。
- 关键设计：
  - `queue_size` 过小 -> 排队溢出 -> `error_rate > 0`（触发正确性淘汰）；
  - `worker_threads` 过小 -> 吞吐不足 / P99 延迟超标（触发硬约束淘汰）；
  - `cache_size` 影响峰值内存。
- 正确性契约：`error_rate == 0`。
- 硬约束：`throughput >= 8000`、`p99_latency_ms <= 30`、`error_rate <= 0`。

## 实现要点

- 后端仅用标准库：`subprocess` / `resource` / `threading` / `http.server` / `json` / `random` / `statistics` / `time` / `argparse` / `itertools`。
- CPU 采集：`resource.getrusage(resource.RUSAGE_CHILDREN)` 在 spawn 前后取差值。
- 峰值内存：目标程序内 `resource.getrusage(RUSAGE_SELF).ru_maxrss`，做 macOS/Linux 平台兼容。
- 配对交错执行：每批实验先锚定 baseline 1 轮，再按轮次交错执行候选，降低时间漂移噪声。
- Pareto 支配：对 minimize 指标，A 支配 B 当且仅当 A 所有指标 <= B 且至少一个严格 <。

## 运行时长参考

- 单次目标程序运行约 0.2~3 秒；
- 默认 20 个候选实验 × 3 轮重复，整体约 1~2 分钟完成，可通过 `--max-experiments` 调小。
