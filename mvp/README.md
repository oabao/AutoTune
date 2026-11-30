# RSI Platform · MVP（第一版真实实现）

这是「RSI 通用程序自动调优平台」的**第一版 MVP**，严格按 `docs/` 中设计文档的
MVP 验收标准落地：**接入一个此前未适配过的程序，自动发现 → 建立基线 → 参数搜索 →
真实运行 → 正确性验证 → 多目标 Pareto 评价 → 交付可复现的优化结果**。

## 一句话说明

一个 Go 写的 CSV 分组聚合程序（目标程序），配一套 Python 写的调优引擎，
对 300 万行真实交易数据自动搜索最优参数组合，最终输出「基线 vs 优化后」的
真实性能改善与 Pareto 前沿报告。

## 快速开始

```bash
# 1. 生成测试集（已生成可跳过，300 万行约 100MB）
cd dataset && python3 generate_dataset.py --rows 3000000 --out transactions.csv && cd ..

# 2. 编译 Go 目标程序（已编译可跳过）
#    需要 Go 工具链，见下方「Go 工具链说明」
cd target && go build -o bin/transagg ./transagg && go build -o bin/httpsrv ./httpsrv && cd ..

# 3a. Web 工作台模式（推荐）：实时查看调优全过程，可切换目标程序
python3 main.py --serve --port 8000
# 浏览器打开 http://127.0.0.1:8000

# 3b. CLI 模式：指定目标程序，跑完生成 HTML 优化报告
python3 main.py --program http-service --max-experiments 30 --repetitions 3
python3 main.py --program transactions-agg --max-experiments 30 --repetitions 3
open report/optimization_report.html
```

## Web 工作台

`python3 main.py --serve` 启动后，浏览器打开 http://127.0.0.1:8000 可实时看到：

- **优化概览**：候选总数 / Pareto 前沿数 / 正确性失败数 / 基线指标 / 最优改善
- **Pareto 前沿散点图**：耗时 vs 峰值内存（红=基线、黄=前沿、蓝=被支配、灰=失败）
- **性能趋势图**：耗时与内存随候选的变化
- **候选列表**：每个候选的参数、判定、改善率（实时追加）
- **Agent 活动日志**：Planner/Analyst/Optimizer/Experiment/Evaluator 的实时动作流

页面每 500ms 轮询一次 `/api/state`，点击「重新运行优化」可随时重启任务。

## 目录结构

```
mvp/
├── main.py                  # 入口：跑通闭环 + 生成报告
├── rsi/
│   ├── models.py            # 数据模型（参数/候选/观测/评价）
│   ├── adapter.py           # Generic Adapter：以「可执行程序」方式接入 Go 程序
│   ├── search.py            # Search Engine：采样 + 约束校验 + 去重
│   ├── experiment.py        # Experiment Worker：多轮真实运行 + 取中位数
│   ├── evaluator.py         # Evaluator：正确性 → 性能对比 → Pareto 支配
│   ├── engine.py            # 编排完整闭环
│   └── report.py            # 生成 HTML 优化报告
├── target/
│   ├── transagg/main.go     # 目标程序1：CSV 分组聚合（Go）
│   ├── httpsrv/main.go      # 目标程序2：模拟 HTTP 服务（Go）
│   └── bin/                 # 编译产物（transagg + httpsrv）
├── dataset/
│   ├── generate_dataset.py  # 测试集生成器（固定种子，可复现）
│   └── transactions.csv     # 300 万行真实测试数据
├── web/
│   ├── server.py            # Web 服务（REST API + 静态文件，纯标准库）
│   └── static/              # 工作台前端（index.html / app.js / style.css）
└── report/
    └── optimization_report.html  # 优化报告（CLI 模式生成）
```

## 目标程序与测试集

- **目标程序** `transagg`：Go 编写的 CSV 分组聚合，按 `category` 统计总金额、
  交易笔数、去重用户数。可调参数：
  - `workers`（1~16）goroutine 并发度 —— 真实影响耗时与内存的权衡
  - `buffer`（4~512 KB）bufio 缓冲区 —— 影响 IO 效率与内存
  - `batch`（1000~100000）批大小 —— 影响内存分配与通信频率
- **测试集** `transactions.csv`：300 万行交易数据（user_id/amount/category/ts），
  固定随机种子生成，保证可复现。
- **正确性契约**：程序输出确定性 `checksum`，任何参数组合下必须一致，否则判正确性失败。

**目标程序 2** `httpsrv`：Go 编写的模拟 HTTP 服务，通过「有界队列 + worker 池」并发处理
合成请求。可调参数：
- `workers`（1~16）并发度 —— 影响吞吐与 P99（过低吞吐不足、过高延迟上升）
- `queue`（10~1000）队列容量 —— 过小 → 排队溢出 → error_rate > 0
- `cache`（1~32 MB）缓存大小 —— 影响峰值内存
- 正确性契约：`error_rate == 0`（无请求丢失）；硬约束：吞吐 ≥ 50000 req/s、P99 ≤ 10ms。

**「任意程序接入」**：两个程序通过 `rsi/adapter.py` 的 Adapter 注册表接入，各自声明
参数元数据、优化目标、硬约束、正确性契约；引擎与工作台对它们一视同仁，工作台顶部可切换。

## 核心闭环（对应文档五平面）

| 文档平面 | MVP 落地 |
|---|---|
| Control Plane | `main.py` 入口 + 优化报告 |
| RSI Intelligence | `engine.py`（Planner/Analyst/Optimizer/Evaluator 的角色日志） |
| Adapter Plane | `adapter.py`（进程级 Generic Adapter + 参数元数据） |
| Experiment Plane | `experiment.py`（真实 spawn + CPU/内存采集 + 多轮重复） |
| Knowledge & Data Plane | 报告中的候选历史 + Pareto 前沿（本期先做记录） |

三条铁律均落地：**正确性优先**（checksum 门禁）、**多目标 Pareto**（不加权求和）、
**参数来自真实 schema**（采样范围来自 Adapter 元数据）。

## 真实效果示例（本机 300 万行）

```
基线（默认 workers=1）：耗时 625 ms | 峰值内存 145 MB
最优 Pareto 候选（workers=5）：耗时 273 ms（改善 +56.4%）
```

并发度越高耗时越短但内存越大，形成真实的 Pareto 权衡——报告中的散点图直观展示了
这条「时间-内存」前沿，用户可根据部署资源约束选择。

## Go 工具链说明

目标程序是 Go，需 Go ≥ 1.21。本机因 brew 沙箱限制改用官方预编译包安装：

```bash
# 已安装于 ~/rsi-toolchain/go，如需重新获取：
curl -L -o go.tar.gz https://mirrors.aliyun.com/golang/go1.22.5.darwin-arm64.tar.gz
tar -xzf go.tar.gz -C ~/rsi-toolchain
export PATH="$HOME/rsi-toolchain/go/bin:$PATH"
```
