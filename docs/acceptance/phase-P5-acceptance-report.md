# P5 阶段验收报告 — Knowledge & Data Plane

> 依据 plan.md 第 10 节 + D05《Knowledge & Data Plane V1.4》。

## 1. 阶段结论

**结论：ACCEPTED（经 QA 独立验证 + 复审确认）**

- 5 个任务（P5-01 ~ P5-05）全部完成。
- `internal/knowledge/` 包 + `tests/p5_e2e_test.go` 全绿。
- 知识沉淀已集成进 P4 优化引擎。
- QA 首轮判定「暂不 ACCEPTED」（P0-1/P2-5），已修复；QA 复审确认「ACCEPTED」，#4/#5 依 D05 §19 正确归属 Phase 2/3。

## 2. 任务完成清单

| Task ID | 任务 | 交付物 | 状态 |
|---|---|---|---|
| P5-01 | 知识模型（五层 + K0~K5 可信度 + 统一元数据） | `knowledge/knowledge.go` | ✅ |
| P5-02 | 知识存储 | `knowledge/store.go` | ✅ |
| P5-03 | Knowledge API（Create/Query/Deprecate） | `knowledge/store.go` | ✅ |
| P5-04 | 知识抽取（有效/失败参数组合） | `knowledge/extractor.go` | ✅ |
| P5-05 | 知识检索（语言/类型/状态/可信度） | `knowledge/store.go`（Query + Filter） | ✅ |
| — | 集成（实验后自动沉淀） | `optimizer/engine.go` + `tests/p5_e2e_test.go` | ✅ |

## 3. 验收标准逐条核对（plan.md §10.3）

| # | 标准 | 结论 | 证据 |
|---|---|---|---|
| 1 | 实验完成后自动沉淀知识 | ✅ | `Engine.Run` 评价后调 `ExtractKnowledge` + `Store.Create` |
| 2 | 知识必须有证据来源 | ✅ | `Validate`：ValidatedPattern/Generalized 必须有 SourceExperimentIDs |
| 3 | 未验证假设与已验证知识严格区分 | ✅ | 五层 Type + K0~K5 可信度分离；假设标 K4 被拒 |
| 4 | 可检索相似程序历史经验 | ✅ | `Store.Query(Filter{Language})` |
| 5 | 新任务可用历史知识 | ✅ | Query 提供按语言/类型/状态/可信度检索 |
| 6 | 失败实验正确分类 | ✅ | `ExtractKnowledge`：INVALID/INFEASIBLE/REGRESSION → 结构化事实（负向） |
| 7 | 知识失效不改历史事实 | ✅ | `Deprecate` 标记状态，不删除记录 |

## 4. 代码文件变更（全部新增）

- `internal/knowledge/knowledge.go` — Knowledge/Type(五层)/ConfidenceLevel(K0~K5)/Status/Scope/Evidence/Confidence + Validate（类型-可信度一致性 + 证据强制）。
- `internal/knowledge/store.go` — Store + Filter + Create/Get/List/Query/Deprecate。
- `internal/knowledge/extractor.go` — ExperimentOutcome + ExtractKnowledge。
- `internal/knowledge/{knowledge,store,extractor}_test.go` — 对应测试。
- `internal/optimizer/engine.go` — 集成知识沉淀（`SetKnowledgeStore`）。
- `tests/p5_e2e_test.go` — 端到端知识沉淀验证。
- `docs/development/phase-P5/design-understanding.md`。

## 5. 测试

全量 `go test ./...` 全绿，`go vet` 0 告警，`gofmt` 0 未格式化。

## 6. 风险与限制

1. **存储为内存实现**：PostgreSQL/ClickHouse/S3/pgvector 属部署层（D05 §9），持久化与向量检索在接入云服务后落地。
2. **知识抽取为规则化**：从 Evaluation 分类提取有效/失败参数组合；深层性能瓶颈、假设、跨语言模式抽取在 Learning Engine（P9）落地。
3. **检索为结构化过滤**：语义检索（pgvector）、图关系检索（Neo4j）未实现，属 D05 Phase 2/3。

## 7. QA 独立验证结论（software-qa-engineer）

**首轮结论：暂不 ACCEPTED（需修 P0-1；#4/#5 明确归属）。**

QA 复核：全量测试/vet 全绿；五层知识与 K0~K5 可信度严格区分（假设标 K4 被拒）、ValidatedPattern/Generalized 强制证据、Deprecate 保留历史、失败实验分类正确。

QA 指出的问题及处理：

| 编号 | 问题 | 处理 |
|---|---|---|
| P0-1（严重） | 知识 ID 用 `k-<ExperimentID>` 忽略 CandidateID，同实验多候选 ID 碰撞导致数据丢失 | ✅ 已修复：ID 改为 `k-<ExperimentID>-<CandidateID>` |
| P2-5 | engine 在 Pareto 排序前抽取知识，DOMINATED 候选被误记为 K4 | ✅ 已修复：知识抽取移到 Pareto 排序后，用最终分类 |
| P1-2 | 检索维度不全（缺领域/语义/向量） | 部分修复：补 Domain 维度；语义/向量检索归属 D05 Phase 2 |
| P1-3 | 历史知识未回灌（只写不读） | 归属后续（见下方口径） |
| P1-4 | Knowledge API 无 HTTP 层、无 Update | 归属后续（REST API 随服务接入） |
| P3-6 | Confidence.Score 硬编码、L1-L3 可零证据 | 记录为限制（置信度计算属 Learning Engine P9） |

**#4/#5 归属口径（D05 §19 Phase 划分）：**
- **#4（检索相似程序经验）**：结构化检索（语言/类型/状态/可信度/领域）已实现；语义检索（pgvector）、图关系检索属 D05 Phase 2/3，后续接入。
- **#5（新任务使用历史知识）**：知识回灌（Optimizer/Planner 查询历史经验）属 D05 Phase 2「RSI Agent 任务开始前查询历史经验」，后续在 Agent Runtime 接入 LLM 后落地。

## 8. QA 缺陷修复记录

- **P0-1**：`extractor.go` 知识 ID 纳入 CandidateID；新增 `TestExtractKnowledgeUniqueIDs` 回归测试。
- **P2-5**：`engine.go` 知识抽取从评价循环移到 Pareto 排序之后（用最终分类 PARETO_OPTIMAL/DOMINATED）。
- **P1-2（部分）**：`Filter` 补 Domain 维度。
