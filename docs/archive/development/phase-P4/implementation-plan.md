# P4 实施计划 — RSI Core 与 Optimization Engine

> TDD loop。包统一放 `internal/optimizer/`。

## 任务总览

| Task ID | 任务 | 文件 | 状态 |
|---|---|---|---|
| P4-01 | Goal Manager | `goal.go` | IN_PROGRESS |
| P4-02 | Program Analyzer | `program.go` | TODO |
| P4-03 | Agent Runtime | `agent.go` | TODO |
| P4-04 | Search Space Builder | `space.go` | TODO |
| P4-05 | Search Engine | `search.go` | TODO |
| P4-06 | Candidate Manager | `candidate.go` | TODO |
| P4-07 | Evaluator | `evaluator.go` | TODO |
| — | 编排闭环 | `engine.go` | TODO |

## 核心数据结构

```go
// P4-01 Goal
type Constraint struct { Metric string; Operator string; Value float64 }
type Goal struct { ID string; Minimize []string; Constraints []Constraint; MaxExperiments int }
func (g *Goal) Validate() error // operator ∈ {>=,<=,>,<,==}，minimize 非空，预算>0

// P4-04 Space
type Parameter struct { Name string; Type string; Min,Max,Step float64; Enum []string; Default any }
type SearchSpace struct { Parameters []Parameter }
func BuildSpace([]adapter.ParameterSchema) (*SearchSpace, error)

// P4-05 Search
type Searcher interface { Propose(*SearchSpace, int) []map[string]any }
type RandomSearch struct{ rng *rand.Rand }
type GridSearch struct{}

// P4-06 Candidate
type Candidate struct { ID string; Config map[string]any; ParentID string }
func ParetoFront([]*EvaluatedCandidate, []string) []*EvaluatedCandidate

// P4-07 Evaluator
const (ClassInvalid="INVALID"; ClassInfeasible="INFEASIBLE"; ClassRegression="REGRESSION";
       ClassParetoOptimal="PARETO_OPTIMAL"; ClassDominated="DOMINATED")
type Evaluation struct { Classification string; Metrics map[string]float64; Correctness bool }
func Evaluate(res *benchmark.BenchmarkResult, baseline map[string]float64, goal *Goal) *Evaluation

// 编排
type Engine struct{ ... }
func (e *Engine) Run(goal *Goal, program *ProgramInfo) (*Report, error)
```

## 评价六步（D02 §9.2）

1. Correctness：`BenchmarkResult.Correctness.Passed` → 否则 INVALID。
2. Constraint：每个约束 `metric op value` → 不满足 INFEASIBLE。
3. Performance：与基线比，任一 minimize 目标恶化超过阈值 → REGRESSION。
4. Statistical：多轮 StdDev 是否可信（MVP 简化：轮次>=3）。
5. Pareto：非支配排序。
6. Classification：输出分类。

## MVP 验收（plan.md §9.4）

用 Go 示例程序（examples/go-demo）跑通 8 步闭环，输出优化报告。`tests/` 加 e2e。
