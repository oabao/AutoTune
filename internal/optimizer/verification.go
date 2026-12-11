package optimizer

import (
	"fmt"
	"maps"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
)

// VerificationGoal reconstructs the inputs from task creation. Current
// manifest declarations are used only by historical unbound runs.
func (g *Goal) VerificationGoal(f adapter.FrozenContract, level adapter.EvolutionLevel) (*Goal, error) {
	policy, err := f.VerificationFor(level)
	if err != nil || policy == nil {
		return g, err
	}
	if g == nil {
		return nil, fmt.Errorf("verification goal missing")
	}
	out := *g
	out.verification = nil
	out.practicalEffectOrigin = ""
	out.PracticalEffects = maps.Clone(f.Verification.MetricEffects)
	id, err := out.EvaluatorConfigID()
	if err != nil {
		return nil, err
	}
	if id != f.Verification.EvaluatorID {
		return nil, fmt.Errorf("verification evaluator_id mismatch: frozen %s, goal %s", f.Verification.EvaluatorID, id)
	}
	out.verification = policy
	if len(policy.MetricEffects) > 0 && out.PracticalEffects == nil {
		out.PracticalEffects = make(map[string]float64)
	}
	maps.Copy(out.PracticalEffects, policy.MetricEffects)
	return &out, nil
}

// ParameterGoal prepares the parameter loop. A source-only declaration still
// reaches the source loop. Any parameter it proposes is rejected at G2.
func (g *Goal) ParameterGoal(f adapter.FrozenContract) (*Goal, error) {
	if f.Verification != nil {
		if _, bound := f.Verification.Layers[string(adapter.LevelL1)]; !bound {
			if err := f.CheckVerification(); err != nil {
				return nil, err
			}
			return g, nil
		}
	}
	return g.VerificationGoal(f, adapter.LevelL1)
}

func (g *Goal) PracticalEffectsSummary(origin string) string {
	if v := g.verification; v != nil {
		origin = "冻结契约 " + v.ID
	}
	return PracticalEffectsSummaryFrom(g.PracticalEffects, origin)
}

// EvaluateTaskCandidate checks the execution reference against the independent
// task snapshot immediately before scoring. Source tests come from RunTests.
func EvaluateTaskCandidate(task adapter.FrozenContract, req adapter.AdmissionRequest, change *adapter.CandidateChange,
	program string, sourceTests *adapter.Result, result *benchmark.BenchmarkResult, baseline map[string]float64,
	stats map[string]benchmark.MetricStats, goal *Goal) (*Evaluation, error) {
	if goal == nil {
		return nil, fmt.Errorf("verification goal missing")
	}
	if req.Contract.VerificationHash != task.VerificationHash || req.Binding.VerificationHash != task.VerificationHash {
		return nil, fmt.Errorf("candidate verification binding differs from task snapshot")
	}
	if err := req.Contract.CheckVerification(); err != nil {
		return nil, err
	}
	effective, err := goal.VerificationGoal(task, req.Facts.Level)
	if err != nil {
		return nil, err
	}
	if result == nil {
		return nil, fmt.Errorf("candidate benchmark result missing")
	}
	if effective.verification != nil {
		if change == nil {
			return nil, fmt.Errorf("candidate_change missing for %s", effective.verification.ID)
		}
		if req.Stage != adapter.StagePrescreen && req.Stage != adapter.StageExecution {
			return nil, fmt.Errorf("verification requires classified candidate facts")
		}
		if verdict := adapter.AdmitCandidate(req); verdict.Verdict != adapter.VerdictPass {
			return nil, fmt.Errorf("%s: %s", verdict.Code, verdict.Reason)
		}
		switch effective.verification.Correctness {
		case "source-tests+benchmark":
			if sourceTests == nil || sourceTests.Status != adapter.StatusSuccess {
				return nil, fmt.Errorf("verification %s requires successful source tests", effective.verification.ID)
			}
		case "benchmark":
			// EvaluateBoundCandidate checks the real benchmark correctness result below.
		default:
			return nil, fmt.Errorf("unsupported correctness check %q", effective.verification.Correctness)
		}
	}
	if change != nil {
		if err := change.Validate(task, req.Facts, program); err != nil {
			return nil, err
		}
		return EvaluateBoundCandidate(change.EvaluatorConfigID, result, baseline, stats, effective)
	}
	return EvaluateWithBaselineStats(result, baseline, stats, effective), nil
}

// Statistical verdicts require measurements for every objective on both
// sides. Use the same independent-sample count as the statistical test.
func verificationEvidence(v *adapter.VerificationContract, goal *Goal, res *benchmark.BenchmarkResult,
	baseline map[string]float64, stats map[string]benchmark.MetricStats) string {
	for _, metric := range goal.Minimize {
		_, haveBaseline := baseline[metric]
		bs, haveStats := stats[metric]
		cs := res.Metrics[metric]
		if !haveBaseline || !haveStats || cs == nil {
			return fmt.Sprintf("验证契约 %s 缺少目标 %s 的基线或候选采样", v.ID, metric)
		}
		bn := sampleFromStats("baseline", &bs).N
		cn := sampleFromStats("candidate", cs).N
		if bn < v.MinRounds || cn < v.MinRounds || res.Rounds < v.MinRounds {
			return fmt.Sprintf("验证契约 %s 要求至少 %d 轮，%s 基线 %d、候选 %d、完成轮次 %d",
				v.ID, v.MinRounds, metric, bn, cn, res.Rounds)
		}
	}
	return ""
}
