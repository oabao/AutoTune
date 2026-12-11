package replay

import (
	"fmt"
	"sort"
	"sync"
	"time"

	"rsi-platform/internal/artifact"
)

// Recorder 采集可回放工件：组装六要素 → sha256 落盘（复用 artifact.Manager）→ 内存态索引。
//
// 采集/落盘失败不阻断在线优化主链路（best-effort），由调用方决定如何记录错误。
// Recorder 为 nil 时在线主链路 no-op（由 Runner 判空后跳过）。
type Recorder struct {
	artifacts *artifact.Manager // 可选：nil 时仅内存态
	mu        sync.Mutex
	byTask    map[string]*ReplayArtifact
}

// NewRecorder 创建工件采集器。am 为 nil 时仅内存态（不落盘）。
func NewRecorder(am *artifact.Manager) *Recorder {
	return &Recorder{artifacts: am, byTask: make(map[string]*ReplayArtifact)}
}

// Capture 组装并保存一份可回放工件。
func (r *Recorder) Capture(spec CaptureSpec) (*ReplayArtifact, error) {
	if spec.TaskID == "" {
		return nil, fmt.Errorf("回放工件缺少 task_id")
	}
	spec.Workload.Object = spec.Workload.Object.Clone()
	if spec.Verification != nil {
		frozen := spec.Verification.Clone()
		if frozen.Verification == nil {
			return nil, fmt.Errorf("replay verification snapshot missing")
		}
		if err := frozen.CheckVerification(); err != nil {
			return nil, err
		}
		spec.Verification = &frozen
	}
	art := &ReplayArtifact{
		Verification:   spec.Verification,
		TaskID:         spec.TaskID,
		ProgramID:      spec.ProgramID,
		AdapterID:      spec.AdapterID,
		AdapterVersion: spec.AdapterVersion,
		SourceType:     spec.SourceType,
		Rounds:         spec.Rounds,
		SourceSnapshot: spec.SourceSnapshot,
		ConfigSnapshot: ConfigSnapshot{
			ProgramVersion: spec.ConfigSnapshot.ProgramVersion,
			WorkDir:        spec.ConfigSnapshot.WorkDir,
			Environment:    CloneEnv(spec.ConfigSnapshot.Environment),
			Configuration:  CloneConfig(spec.ConfigSnapshot.Configuration),
		},
		BuildSpec: CloneBuildSpec(spec.BuildSpec),
		Workload:  spec.Workload,
		Goal:      CloneGoal(spec.Goal),
		Baseline:  CloneFloatMap(spec.Baseline),
		// 深拷贝：工件必须与采集方的 map 彻底脱钩（调用方之后改写它不能污染历史记录，
		// 否则「回放可复现」这个承诺就建立在一个可变引用上）。
		PracticalEffects: CloneFloatMap(spec.PracticalEffects),
		StrategyContext: StrategyContext{
			ReplaySeed:       DeriveReplaySeed(spec.TaskID),
			ActiveStrategies: CloneStrategyVersions(spec.ActiveStrategies),
		},
		CapturedAt: time.Now().UTC(),
	}

	payload, err := art.Payload()
	if err != nil {
		return nil, err
	}

	if r.artifacts != nil {
		saved, err := r.artifacts.Save(art.TaskID, "", artifact.ArtifactReplay, payload)
		if err != nil {
			return nil, err
		}
		art.File = saved.StorageURI
		art.SHA256 = saved.Hash
	} else {
		art.SHA256 = ComputeSHA256(payload)
	}

	r.mu.Lock()
	r.byTask[art.TaskID] = art
	r.mu.Unlock()
	return art, nil
}

// List 返回全部工件（按 TaskID 稳定排序）。
func (r *Recorder) List() []*ReplayArtifact {
	r.mu.Lock()
	defer r.mu.Unlock()
	keys := make([]string, 0, len(r.byTask))
	for k := range r.byTask {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]*ReplayArtifact, 0, len(keys))
	for _, k := range keys {
		out = append(out, r.byTask[k])
	}
	return out
}

// ListBySourceType 返回指定 SourceType 的工件（按 TaskID 稳定排序）。
//
// P0 回放任务集只纳入可复现的 binary 型程序，docker 型 domain（starrocks/pulsar）被排除，
// 避免回放对真实集群产生 ApplyConfiguration/benchmark 外部副作用。
func (r *Recorder) ListBySourceType(sourceType string) []*ReplayArtifact {
	all := r.List()
	out := make([]*ReplayArtifact, 0, len(all))
	for _, a := range all {
		if a.SourceType == sourceType {
			out = append(out, a)
		}
	}
	return out
}

// Get 返回指定 TaskID 的工件。
func (r *Recorder) Get(taskID string) (*ReplayArtifact, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	a, ok := r.byTask[taskID]
	return a, ok
}
