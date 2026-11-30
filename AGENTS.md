# AGENTS.md — AI 开发长期规则

本项目是 RSI 通用程序自动调优平台。AI Coding Agent 必须遵守以下规则（源自 `plan.md`）。

## 核心规则

1. **先读设计，再开发**：每个阶段开始前，必须阅读该阶段指定的所有设计文档，不得脱离设计自行改变核心架构。
2. **先检查仓库，再创建代码**：不得重复创建模块，不得删除已有功能。
3. **按阶段串行执行**：按 ROADMAP.md 顺序，当前阶段未 ACCEPTED 不得进入下一阶段。
4. **必须真正实现**：不能只生成接口/空方法/Mock/TODO；不得用固定数据模拟真实功能。
5. **测试优先**：每个功能必须有测试（Unit/Integration/Contract/E2E）；测试失败必须修复，不能跳过。
6. **安全优先**：目标程序执行必须经 Worker/Sandbox；Agent 不得绕过正确性检查、Evaluator、审批流程。
7. **架构一致**：模块间通过已定义的 API/事件/Schema 交互，禁止跨模块直连内部数据库。
8. **记录所有变更**：更新 TASKS.md / ROADMAP.md / DECISIONS.md / 状态文件 / 验收报告。
9. **诚实报告**：未完成/测试失败/依赖缺失就如实报告 BLOCKED，不得标记为 ACCEPTED。
10. **持续执行**：阶段 ACCEPTED 后自动读取下一阶段设计继续。

## 技术栈（已决策，见 DECISIONS.md）

- 语言：Go（1.22）
- 数据库：PostgreSQL（Docker 运行）
- ORM：GORM
- Web 框架：Gin
- 测试：go test（标准库）

## 禁止事项

- 不允许 AI 生成代码、Shell 命令、构建脚本未经 Sandbox 直接执行。
- 不允许绕过 Evaluator 或修改正确性硬约束。
- 不允许将未验证的优化结论写入已验证知识库。
- 不允许自行批准生产变更。
- 不允许仅凭阶段标题自行设计实现方案。

## 模块边界（约定）

- RSI Core 不依赖 Pulsar / StarRocks 具体实现，领域差异走 Adapter / Manifest / Domain Knowledge。
- 每个阶段的代码、测试、设计文档、验收报告、项目状态都必须持久化，保证跨会话无缝接续。
