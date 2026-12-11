// Package replay 实现 Shadow Evaluation 的离线回放（影子评估回放）。
//
// 它把历史优化任务（源码快照 + 初始配置 + BuildSpec + 工作负载 + Goal + 基线 + 策略上下文）
// 采集为可回放工件，并在隔离作用域下用候选策略真实重跑优化闭环，产出可复现结果，
// 供 ShadowEvaluator 对比「候选 vs 当前」从而决定策略晋级/回滚。
//
// 依赖方向（防环铁律）：replay → {meta, optimizer, benchmark, adapter, artifact, worker}；
// 不依赖 controlplane 与任何领域包（starrocks/pulsar）。
package replay

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"time"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/optimizer"
)

// SourceSnapshot 是 source 型程序的源码快照（D02 §10 可回放工件要素一）。
type SourceSnapshot struct {
	File    string `json:"file"`    // 相对 WorkDir 的源文件路径
	Content string `json:"content"` // 源码全文
	SHA256  string `json:"sha256"`  // Content 的 sha256（与 artifact.Manager 一致）
}

// ConfigSnapshot 是任务启动时的配置快照（可回放工件要素二/三）。
type ConfigSnapshot struct {
	ProgramVersion string                 `json:"program_version"`
	WorkDir        string                 `json:"work_dir"`
	Environment    map[string]string      `json:"environment"`
	Configuration  map[string]interface{} `json:"configuration"` // 任务启动时初值（深拷贝）
}

// StrategyContext 是任务运行时的策略上下文（可回放工件要素七）。
type StrategyContext struct {
	ReplaySeed       int64          `json:"replay_seed"`       // 归属工件，由 TaskID 确定性派生
	ActiveStrategies map[string]int `json:"active_strategies"` // strategy_type → 当时 ACTIVE version（审计）
}

// ReplayArtifact 是可回放工件（D02 §10 可回放工件模型）。
type ReplayArtifact struct {
	Verification    *adapter.FrozenContract `json:"verification,omitempty"`
	TaskID          string                  `json:"task_id"`
	ProgramID       string                  `json:"program_id"`
	AdapterID       string                  `json:"adapter_id"`
	AdapterVersion  string                  `json:"adapter_version"`
	SourceType      string                  `json:"source_type"` // binary/docker/source
	Rounds          int                     `json:"rounds"`      // benchmark 轮次
	SourceSnapshot  *SourceSnapshot         `json:"source_snapshot,omitempty"`
	ConfigSnapshot  ConfigSnapshot          `json:"config_snapshot"`
	BuildSpec       *adapter.BuildSpec      `json:"build_spec,omitempty"`
	Workload        benchmark.Workload      `json:"workload"`
	Goal            *optimizer.Goal         `json:"goal"`
	Baseline        map[string]float64      `json:"baseline"`
	StrategyContext StrategyContext         `json:"strategy_context"`
	File            string                  `json:"-"` // 落盘 URI（artifact.Manager.StorageURI）
	SHA256          string                  `json:"-"` // 工件字节的 sha256
	CapturedAt      time.Time               `json:"captured_at"`

	// PracticalEffects 是任务当时**实际生效**的指标门槛表（指标名 → 比例，含平台缺省）。
	//
	// # 为什么必须存进工件
	//
	// 阈值是**运行时**从 Adapter Manifest 派生的，不在用户提交的 Goal 里（用户端未
	// 开放声明，见 optimizer.Goal.PracticalEffects）。于是同一个工件在 Adapter 版本
	// 变化后重放，就会用到不同阈值 —— 而回放存在的意义就是「可复现地重放历史」，
	// 不是「拿今天的手册重判昨天的数据」。存下来之后，回放用的阈值与当初判定用的
	// 阈值逐字相同。
	//
	// # 字段名与向后兼容
	//
	// json 名 `practical_effects` 与 optimizer.Goal.PracticalEffects、
	// optimizer.Report.PracticalEffects 一致（同一件事的三个视角：历史快照 /
	// 输入契约 / 生效快照），读工件的人不必记两套名字。
	// `omitempty` + 缺失容错：**老工件没有这个键**，反序列化后为零值 nil，
	// 此时回放回落当前 Adapter 声明并 emit 说明（见 ReplayExecutor.Execute）——
	// 不允许静默，因为那种情况下「可复现」已经降级成「可重跑」。
	PracticalEffects map[string]float64 `json:"practical_effects,omitempty"`
}

// CaptureSpec 是 Recorder.Capture 的输入（六要素 + 策略上下文 + 生效门槛）。
type CaptureSpec struct {
	Verification     *adapter.FrozenContract
	TaskID           string
	ProgramID        string
	AdapterID        string
	AdapterVersion   string
	SourceType       string
	Rounds           int
	SourceSnapshot   *SourceSnapshot
	ConfigSnapshot   ConfigSnapshot
	BuildSpec        *adapter.BuildSpec
	Workload         benchmark.Workload
	Goal             *optimizer.Goal
	Baseline         map[string]float64
	ActiveStrategies map[string]int

	// PracticalEffects 是本次任务**实际生效**的指标门槛表（含平台缺省）。
	//
	// 由采集方（controlplane 的 captureReplayArtifact）从
	// optimizer.Report.PracticalEffects 取 —— 那是判定时真正用的那份，
	// 而不是采集时重新解算的一份，避免「报告里的门槛」与「工件里的门槛」分叉。
	// 为空时工件不带该字段（老工件形态），回放会回落当前 Adapter 声明并 emit。
	PracticalEffects map[string]float64
}

// CloneConfig 深拷贝配置 map（保留原始标量类型，int 不转 float64）。
func CloneConfig(m map[string]interface{}) map[string]interface{} {
	if m == nil {
		return nil
	}
	out := make(map[string]interface{}, len(m))
	for k, v := range m {
		out[k] = cloneConfigValue(v)
	}
	return out
}

func cloneConfigValue(v interface{}) interface{} {
	switch t := v.(type) {
	case map[string]interface{}:
		return CloneConfig(t)
	case []interface{}:
		out := make([]interface{}, len(t))
		for i, e := range t {
			out[i] = cloneConfigValue(e)
		}
		return out
	case []string:
		out := make([]string, len(t))
		copy(out, t)
		return out
	case map[string]string:
		out := make(map[string]string, len(t))
		for k, sv := range t {
			out[k] = sv
		}
		return out
	default:
		return v
	}
}

// CloneEnv 深拷贝环境变量 map。
func CloneEnv(m map[string]string) map[string]string {
	if m == nil {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// CloneBuildSpec 深拷贝构建/测试/验证契约。
func CloneBuildSpec(s *adapter.BuildSpec) *adapter.BuildSpec {
	if s == nil {
		return nil
	}
	b, err := json.Marshal(s)
	if err != nil {
		// 回退浅拷贝：字段均为值类型/结构体切片，逐字段复制保证不共享切片。
		clone := *s
		clone.Checks = append([]adapter.CorrectnessCheck(nil), s.Checks...)
		return &clone
	}
	var out adapter.BuildSpec
	if err := json.Unmarshal(b, &out); err != nil {
		clone := *s
		clone.Checks = append([]adapter.CorrectnessCheck(nil), s.Checks...)
		return &clone
	}
	return &out
}

// CloneGoal 深拷贝优化目标（经由 JSON 序列化，字段均为 JSON 友好类型）。
func CloneGoal(g *optimizer.Goal) *optimizer.Goal {
	if g == nil {
		return nil
	}
	b, err := json.Marshal(g)
	if err != nil {
		clone := *g
		clone.Object = g.Object.Clone()
		clone.Minimize = append([]string(nil), g.Minimize...)
		clone.Constraints = append([]optimizer.Constraint(nil), g.Constraints...)
		return &clone
	}
	var out optimizer.Goal
	if err := json.Unmarshal(b, &out); err != nil {
		clone := *g
		clone.Object = g.Object.Clone()
		clone.Minimize = append([]string(nil), g.Minimize...)
		clone.Constraints = append([]optimizer.Constraint(nil), g.Constraints...)
		return &clone
	}
	return &out
}

// CloneFloatMap 深拷贝 float64 map。
func CloneFloatMap(m map[string]float64) map[string]float64 {
	if m == nil {
		return nil
	}
	out := make(map[string]float64, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// CloneStrategyVersions 深拷贝 strategy_type → version map。
func CloneStrategyVersions(m map[string]int) map[string]int {
	if m == nil {
		return nil
	}
	out := make(map[string]int, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// DeriveReplaySeed 由 TaskID 经 FNV-1a 64 确定性派生回放种子（跨重启确定）。
//
// 候选与当前共用同一 seed，保证影子评估的公平对比（同一历史任务的随机搜索序列一致）。
func DeriveReplaySeed(taskID string) int64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(taskID))
	return int64(h.Sum64())
}

// Payload 返回工件的规范化 JSON（不含 File/SHA256/CapturedAt），供落盘与完整性校验。
func (a *ReplayArtifact) Payload() ([]byte, error) {
	if a == nil {
		return nil, fmt.Errorf("工件为空")
	}
	// File/SHA256 已有 json:"-" 自动排除；CapturedAt 需显式剔除（time.Time 无法用 omitempty 忽略）。
	raw, err := json.Marshal(a)
	if err != nil {
		return nil, err
	}
	var m map[string]interface{}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&m); err != nil {
		return nil, err
	}
	delete(m, "captured_at")
	return json.Marshal(m)
}

// ComputeSHA256 计算数据字节的 sha256 十六进制串（与 artifact.Manager 一致）。
func ComputeSHA256(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
