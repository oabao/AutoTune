# FE0-T 验收报告 —— 前端测试入口（四态自动回归）

- 日期：2026-12-11
- 验收对象：`838e256`（FE0-T 实现；批次基座 `3e7a976` = P6 合并后的 main）
- 设计依据：`docs/development/global-development-plan.md` §前端阶段 0 / FE0-T；`docs/governance/p7b-design.md` Q6；`docs/acceptance/phase-p-stage-report-01.md` §4.6
- 环境：Node/esbuild（vite 传递依赖，无新依赖）；`web/` 下运行

## 0. 结项四问

### ① 后端是否开发完成？

⬜ **本任务无后端改动**。FE0-T 只改 `web/package.json`、`web/tests/*` 与计划文档；Go 代码、HTTP API、Worker 协议、数据库均未变化。

### ② 前端是否开发完成？

✅ 完成：

- `web/package.json`：新增 `"test": "node tests/run-all.mjs"`。
- `web/tests/run-all.mjs`：串行运行 `test:core-hygiene-verdict` → `test:evolution-admission` → `test:task-object` → `test:knowledge-prior`；任一组失败后继续执行其余组，总退出码置 1。
- `web/tests/coreHygieneVerdict.test.ts`：在 P7b 的 29 例上新增 10 条四态边界（未知 status、`files_scanned=0`、PASS+errors、PASS+违规/依赖边、FAIL 汇总矛盾、零扫描优先、ERROR 空 errors、空白/大小写 status），共 39 例。
- 四态口径按 P7b 订正：`PASS | FAIL | INVALID | UNKNOWN`；不再要求 P7a 的绿/青/红/橙/灰红/未知六态。

原始回执：

```text
cd web && npm test
→ RC=0
  [SUMMARY] RUN=39 PASS=39 FAIL=0   （coreHygieneVerdict）
  [SUMMARY] RUN=15 PASS=15 FAIL=0   （evolutionAdmission）
  node:test tests 4 / pass 4 / fail 0（taskObject）
  node:test tests 2 / pass 2 / fail 0（knowledgePrior）

cd web && npm run build
→ exit 0（tsc -b && vite build）
```

### ③ 对外契约是否变了？

✅ **未变**。只新增 npm script 与前端测试文件；`GET/POST` API、JSON 字段、页面路由、Go 协议均未变化。

### ④ 每条验收判据的结果

| # | 判据 | 结果 | 原始输出/用例 |
|---|---|---|---|
| 1 | 四态各有用例 | ✅ | `PASS`（5a）、`FAIL`（5b/5c）、`INVALID`（1/2/4 + 新增 PASS/FAIL 边界）、`UNKNOWN`（6/READY/零扫描/ERROR 空 errors） |
| 2 | `errors` 非空压掉 PASS | ✅ | `PASS + errors=['x'] ⇒ UNKNOWN`；`PASS + errors + files_scanned=0` 优先报错误 |
| 3 | 未知 status 不默认 PASS | ✅ | `READY + 0 违规/0 边 ⇒ UNKNOWN`，reason 保留 `READY` |
| 4 | `files_scanned=0` 不算通过 | ✅ | `PASS + files_scanned=0 ⇒ UNKNOWN`；`FAIL + 零扫描 ⇒ UNKNOWN` |
| 5 | PASS 但带增量判无效 | ✅ | `PASS + 汇总 1/明细 1 ⇒ INVALID`；`PASS + 依赖边 1 ⇒ INVALID` |
| 6 | `npm test` 一次跑全部四组 | ✅ | 四组串行，四份摘要均输出；RC=0 |
| 7 | 任一组失败则总退出码非零，且其余组继续执行 | ✅ | 在独立 worktree 把 `READY` 用例期望改为 `PASS`：该组 `[SUMMARY] RUN=39 PASS=38 FAIL=1`，其余三组仍执行完成，`npm test` RC=1（`/tmp/fe0t-failpath.log`） |
| 8 | 新增断言是承重的（删实现即红） | ✅ | 3 项生产代码单点变异见 §1 |
| 9 | CI 可调用同一入口 | ⚠️ 入口可调用；**仓库仍无 CI**（AGENTS 规则 6b），定期执行者未落地 | `npm test` 可直接作为未来 CI 步骤；本批为人工执行 |

## 1. 变异验证（独立 worktree `/tmp/fe0t-mut`，detach `838e256`）

每次单点修改 `web/src/pages/governance/coreHygieneVerdict.ts`，运行 `npm run test:core-hygiene-verdict`，随后恢复并移除 worktree。基线 `RUN=39 PASS=39 FAIL=0`。

| 变异 | 改动点 | 变红用例 |
|---|---|---|
| `MUT_files_zero` | 去掉 `filesScanned <= 0` 检查 | `PASS + files_scanned=0 ⇒ UNKNOWN`、`FAIL + files_scanned=0 … ⇒ UNKNOWN` |
| `MUT_pass_edges` | PASS 分支只查违规、不查依赖边 | `PASS + 违规 0 / 依赖边 1 ⇒ INVALID` |
| `MUT_errors_guard` | 去掉 `errors.length > 0` 短路 | `PASS + errors=['x'] ⇒ UNKNOWN`、`PASS + errors + 零扫描 ⇒ UNKNOWN（优先报错误）` |

失败路径另有一项变异（把 `READY` 用例期望改成 `PASS`）：`npm test` RC=1，其余三组继续执行并保留各自摘要；见判据 7。

## 2. 设计决策与遗留

- **不引入 vitest**：现有 esbuild（vite 传递依赖）+ Node 已满足「或同等」；避免新增依赖与 lock 变更。`npm test` 是统一入口。
- **六态 → 四态**：P7b 启用绝对零判据后，前端只保留 `PASS/FAIL/INVALID/UNKNOWN`；计划 FE0-T 的文字已按 M2 订正，不再把「基线覆盖 473 条」误读为六态之一。
- **执行者**：`npm test` 可直接用于 CI，但仓库当前无 CI；本批为人工执行，**不写「已验证（含执行者）」的自动兜底**。
- **遗留**：组件库 FE0 仍待做（依赖 FE0-T）；仓库 CI 仍未建立（AGENTS 6b 已登记）。

## 3. 结论

四态判定、六类边界、统一 `npm test` 入口、失败退出码与断言承重性均有原始回执与变异证据；无后端/契约变更。**FE0-T ✅ 完成（可合并）**。

## 4. 证据索引

| 文件 | 内容 |
|---|---|
| `/tmp/fe0t-npm-test.log` | `npm test` 四组摘要（39/15/4/2） |
| `/tmp/fe0t-build.log` | 前端构建 |
| `/tmp/fe0t-failpath.log` | 失败退出码 + 其余组继续执行 |
| `/tmp/fe0t-mut-MUT_{files_zero,pass_edges,errors_guard}.log` | 3 项变异 |
| `/tmp/fe0t-base-verdict.log` | 变异前基线 39/39 |
