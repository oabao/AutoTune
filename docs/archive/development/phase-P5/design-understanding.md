# P5 阶段设计理解 — Knowledge & Data Plane

> 依据 D05《Knowledge & Data Plane V1.4》+ plan.md 第 10 节。

## 1. 阶段目标

让 RSI 从「自动化调优工具」发展为「持续学习系统」：记录经验 → 形成知识 → 利用知识。
核心价值：优化过程形成可复用知识，避免重复从零分析。

## 2. 核心设计原则

1. **知识库不能只是向量数据库**：结构化 + 向量 + 图关系 + 时序数据 + Artifact 分离存储。
2. **五层知识不能混淆**：L1 Raw Evidence → L2 Structured Facts → L3 Hypothesis → L4 Validated Pattern → L5 Generalized。不能把 LLM 的一次推测保存为已验证知识。
3. **可信度 K0~K5**：Raw/Observed/Hypothesis/Experimented/Validated/Generalized；confidence.score 由平台依据证据计算，不用 LLM 自评。
4. **知识必须携带证据**（source_experiment_ids/artifact_ids），禁止只存结论不存证据。
5. **实验数据是知识的事实来源**，失败/负向知识同样重要。
6. **知识失效不删除历史**（ACTIVE/DEPRECATED/SUPERSEDED/INCOMPATIBLE/NEEDS_REVALIDATION）。

## 3. 关键数据结构（统一知识模型，D05 §3.3）

knowledge_id / knowledge_type / title / description / scope{language,domain,runtime} / evidence{source_experiment_ids,artifact_ids} / confidence{level,score} / validity{verified_versions} / status / created_at。

## 4. 模块映射

| 任务 | 模块 | MVP 边界 |
|---|---|---|
| P5-01 知识模型 | `knowledge/knowledge.go` | 五层 + K0-K5 + 统一元数据 |
| P5-02 知识存储 | `knowledge/store.go` | 内存 Repository（PostgreSQL/ClickHouse/S3/pgvector 部署层后续） |
| P5-03 Knowledge API | `knowledge/api.go` | Create/Query/Validate/Deprecate |
| P5-04 知识抽取 | `knowledge/extractor.go` | 从 Evaluation/BenchmarkResult 提取有效/失败/退化知识 |
| P5-05 知识检索 | `knowledge/retrieve.go` | 按语言/类型/状态/可信度检索 |

## 5. 验收标准（plan.md §10.3）

实验后自动沉淀知识；知识有证据来源；未验证假设与已验证知识严格区分；可检索相似程序经验；新任务可用历史知识；失败实验正确分类；知识失效不改历史事实。

## 6. 需要补充的设计

- 无阻塞缺口。D05 完整。
