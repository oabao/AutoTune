# DECISIONS.md — 架构决策记录

| 编号 | 决策 | 原因 | 影响 |
|---|---|---|---|
| DEC-001 | 技术栈 Go 1.22 + PostgreSQL + GORM + Gin | plan.md P1 明确要求；Go 适合控制面/调度 | 全项目 |
| DEC-002 | PostgreSQL 用 Docker 运行 | 本机未装 PostgreSQL，Docker 可用 | P1 数据库 |
| DEC-003 | demo/ 与 mvp/ 保留为 Python 原型参考，不作为正式代码 | 历史快速原型，与 plan.md 技术栈不一致 | 不纳入正式验收 |
| DEC-004 | D10/D11 设计文档缺失，标记为 BLOCKED，P7/P8 前补全 | 设计文档不在 docs/，按 plan.md 规则列补全任务 | P7/P8 前置 |
| DEC-005 | 严格串行执行（P0→P9），每阶段 ACCEPTED 才进下一阶段 | plan.md 3.1 阶段门禁 | 执行顺序 |
| DEC-006 | 设计文档索引存放 ROADMAP.md 的 D01~D11 对照表 | plan.md 要求建立文档索引 | 文档管理 |
| DEC-007 | Go 编译统一 CGO_ENABLED=0 | 本机 clang external-linker 产物缺 LC_UUID，net 包 cgo 触发该问题；控制面/Worker 无需 cgo | 构建方式 |
| DEC-009 | 模型接入走统一 Model Gateway，按「角色」路由，配置存 PostgreSQL | 依据《总体技术架构》§3.2（Model Gateway 独立服务，职责「模型路由和调用」）+ §9.4（所有模型调用统一经网关，支持「按任务选择不同模型」「不同厂商模型」「成本控制」）+ 技术栈 LiteLLM/OpenAI-compatible；模型切换不应影响 RSI Core 业务数据结构 | 模型层 |

### DEC-009 模型网关与按角色路由（补充设计，原文档留白）

**依据**：`docs/总体技术架构、服务拆分与分布式部署设计.md` §3.2 服务清单（Model Gateway = 独立服务，职责「模型路由和调用」）、§9.4 模型网关（统一网关 + 模型路由 + 按任务选模型 + 成本控制）、`docs/RSI 平台总体架构设计.md` 技术栈（LLM Gateway = LiteLLM / OpenAI-compatible）。

**决策**（用户拍板）：
1. 路由粒度 = **按角色分槽**（非只分「分析/编码」两类）。角色槽：`default` / `analyst` / `hypothesis` / `optimizer_param` / `optimizer_source` / `meta_optimizer` / `report`。
2. 配置载体 = **PostgreSQL**（`model_profiles` 表，每角色一行；`role` 唯一索引）。
3. 未配置的槽回退 `default`；全未配置则回退规则化搜索（不用 LLM）。

**约束**：
- `auth_token` 敏感字段不序列化（`json:"-"`）、不进日志、不进 API 响应。
- Agent 只依赖 `llm.Resolver` 接口取模型，不直接感知 DB/网关实现（模型切换不影响 RSI Core 业务数据结构，对齐 §9.4）。
- 网关缓存 DB 配置，变更后 `Refresh()` 失效。

## 待决策项

- DEC-007：是否将 demo/ 与 mvp/ 从仓库移除（当前保留）。
- DEC-008：PostgreSQL 版本选择（默认 latest / 16）。
