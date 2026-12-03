package agent

import (
	"errors"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/sourceutil"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/optimizer"
)

// 本文件守住「task 只给坐标、不给结论」这条约定。
//
// 为什么值得专门写测试：task 文本是整个源码优化环节唯一的信息入口，一句话的暗示就会把
// 「模型自己发现问题」降级成「模型照着提示改」，而那正是这套平台存在的意义。
// 这种退化不会让任何功能测试变红，只会在真实任务里静默地毁掉价值 —— 必须显式守住。

// taskForbiddenWords 是 task 里绝不能出现的方向性词汇。
//
// 分两类：
//   - 判断类（建议/推荐/应该/优先）：平台在替模型下结论；
//   - 手段类（池化/复用/预建/批量）：平台在指定解法，模型只是在执行指令。
var taskForbiddenWords = []string{
	"建议", "推荐", "应该", "优先优化", "优先考虑", "可以尝试", "不妨",
	"线程池", "worker 复用", "复用 worker", "复用线程", "减少创建", "预创建", "缓存 worker",
	"连接池", "池化",
	// 手段类补充：这三个词在源码优化语境里等价于「往某个方向走」，同样属于代模型做判断。
	"并发", "线程", "并行",
}

// TestBuildSourceTaskGivesCoordinates 验证 task 给出的是「去哪拿」而不是「改哪里」。
func TestBuildSourceTaskGivesCoordinates(t *testing.T) {
	ev := &sourceEvidence{
		SourceRoot:       "/tmp/worktree-abc",
		DiagnosticsPath:  "/tmp/worktree-abc/.rsi/evidence/diagnostics.md",
		DiagnosticsRel:   ".rsi/evidence/diagnostics.md",
		ReproduceCommand: "WORKERS=4 node index.js --mode=bench --size=100000 --rounds=5",
		Summary:          "墙钟 154.6 ms；事件循环活跃 11.3%",
		Hotspots:         []string{"parallelSum", "sumChunkSync"},
		Source:           "profile",
	}
	goal := &optimizer.Goal{Minimize: []string{"latency_ms"}}
	baseline := map[string]float64{"latency_ms": 154.6, "cpu_seconds": 0.5}
	model := &sourceutil.ProgramModel{Dependencies: []sourceutil.Dependency{{Name: "worker_threads"}}}

	task := buildSourceTask(goal, baseline, ev, model, "index.js")

	// 1. 四个坐标必须在场：源码根、诊断文件（绝对 + 相对）、复现命令、基线。
	for _, want := range []string{
		"/tmp/worktree-abc",
		"/tmp/worktree-abc/.rsi/evidence/diagnostics.md",
		".rsi/evidence/diagnostics.md",
		"WORKERS=4 node index.js --mode=bench",
		"latency_ms",
		"index.js",
		"worker_threads",
	} {
		if !strings.Contains(task, want) {
			t.Errorf("task 缺少关键坐标 %q\n---\n%s", want, task)
		}
	}

	// 2. 热点函数名绝不能内联：诊断文件里有完整占比与行号，内联一个名字会把注意力锁死。
	for _, hs := range ev.Hotspots {
		if strings.Contains(task, hs) {
			t.Errorf("task 不应内联热点函数名 %q（线索在诊断文件里，让模型自己判断）\n---\n%s", hs, task)
		}
	}

	// 3. 禁用词全表扫描。
	for _, banned := range taskForbiddenWords {
		if strings.Contains(task, banned) {
			t.Errorf("task 出现方向性词汇 %q（平台不得替模型下结论或指定解法）\n---\n%s", banned, task)
		}
	}

	// 4. 必须要求「先讲证据再改代码」与「改完自己验证」——这两条是交付质量的下限，
	//    与「怎么改」无关，因此必须在场。
	if !strings.Contains(task, "先说明你从证据里读到了什么") {
		t.Error("task 必须要求先陈述证据再动手")
	}
	if !strings.Contains(task, "自己跑一次") {
		t.Error("task 必须要求改完自行验证")
	}
	// 5. TDD 安全底线：必须明确禁止改测试用例文件（平台会在编码前后比对 hash）。
	if !strings.Contains(task, "不要修改任何测试用例文件") {
		t.Error("task 必须明确禁止修改测试用例文件（否则 agent 可能改松测试骗过验证）")
	}
	if !strings.Contains(task, "hash") {
		t.Error("task 必须说明「会比对测试文件 hash」，让 agent 知道这条约束是被强制的")
	}
	if !strings.Contains(task, "correctness") {
		t.Error("task 必须点明正确性判据（correctness 字段）")
	}
}

// TestBuildSourceTaskSaysWhenEvidenceMissing 验证：没有诊断文件时如实说明，
// 而不是让模型以为「没有证据 = 没有问题」。
func TestBuildSourceTaskSaysWhenEvidenceMissing(t *testing.T) {
	ev := &sourceEvidence{SourceRoot: "/tmp/wt"}
	task := buildSourceTask(&optimizer.Goal{Minimize: []string{"cpu_seconds"}}, nil, ev, nil, "main.go")

	if !strings.Contains(task, "没有现成的诊断文件") {
		t.Errorf("没有诊断文件时必须如实告知，实际：\n%s", task)
	}
	if strings.Contains(task, "诊断文件（绝对路径）") {
		t.Errorf("没有诊断文件时不得假装有：\n%s", task)
	}
	// 没有任何证据时也不能退化成「凭热点函数名猜」。
	for _, banned := range taskForbiddenWords {
		if strings.Contains(task, banned) {
			t.Errorf("task 出现方向性词汇 %q\n---\n%s", banned, task)
		}
	}
}

// TestBuildSourceTaskHandlesNilEvidence 验证 ev 为 nil 时不 panic（防御性）。
func TestBuildSourceTaskHandlesNilEvidence(t *testing.T) {
	task := buildSourceTask(&optimizer.Goal{}, nil, nil, nil, "")
	if !strings.Contains(task, "你要改进一个现成程序的性能") {
		t.Errorf("nil 证据下 task 仍应完整：\n%s", task)
	}
}

// fakeEvidenceAdapter 用「内嵌接口」的方式只实现关心的两个方法：
// 未实现的方法保留 nil，本组用例不会调用它们（调用了会 panic，正是想要的失败方式）。
type fakeEvidenceAdapter struct {
	adapter.Adapter
	adapter.SourceOptimizationAdapter

	evidence *adapter.Result
	evErr    error
	hotspot  []string
	source   string
	// locateCalls 记录 LocateHotspots 被调用了几次。
	locateCalls int
}

func (f *fakeEvidenceAdapter) CollectEvidence(ctx *adapter.Context) (*adapter.Result, error) {
	return f.evidence, f.evErr
}

func (f *fakeEvidenceAdapter) LocateHotspots(ctx *adapter.Context) (*adapter.Result, error) {
	f.locateCalls++
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Data:   map[string]interface{}{"hotspots": f.hotspot, "source": f.source},
	}, nil
}

// TestCollectSourceEvidencePrefersDiagnostics 验证：有证据能力时优先用它，
// 且**不会**再调一次 LocateHotspots（否则等于把两整套采样跑两遍）。
func TestCollectSourceEvidencePrefersDiagnostics(t *testing.T) {
	fake := &fakeEvidenceAdapter{
		evidence: &adapter.Result{
			Status: adapter.StatusSuccess,
			Data: map[string]interface{}{
				"diagnostics_path":  "/wt/.rsi/evidence/diagnostics.md",
				"diagnostics_rel":   ".rsi/evidence/diagnostics.md",
				"reproduce_command": "node index.js",
				"summary":           "墙钟 100 ms",
				"hotspots":          []string{"foo"},
			},
		},
		hotspot: []string{"should-not-be-used"},
		source:  "heuristic",
	}
	r := New(nil, fake, nil, benchmark.Workload{}, benchmark.RunSpec{})

	ev := r.collectSourceEvidence(fake, &adapter.Context{}, "/wt")

	if ev.DiagnosticsPath == "" || ev.DiagnosticsRel == "" {
		t.Fatalf("诊断路径未透传: %+v", ev)
	}
	if ev.ReproduceCommand != "node index.js" {
		t.Errorf("复现命令未透传: %q", ev.ReproduceCommand)
	}
	if fake.locateCalls != 0 {
		t.Errorf("有证据能力时不应再调 LocateHotspots，实际调用 %d 次", fake.locateCalls)
	}
	if len(ev.Hotspots) != 1 || ev.Hotspots[0] != "foo" {
		t.Errorf("热点应来自证据端，实际 %v", ev.Hotspots)
	}
}

// TestCollectSourceEvidenceFallsBackAndNeverInventsHotspots 验证两点：
//   - 采集失败时退回 LocateHotspots（agent 仍能自己测）；
//   - 热点为空时**保持为空**，不再用任何硬编码函数名兜底。
func TestCollectSourceEvidenceFallsBackAndNeverInventsHotspots(t *testing.T) {
	fake := &fakeEvidenceAdapter{
		evErr:   errors.New("采集失败"),
		hotspot: nil,
		source:  "heuristic",
	}
	r := New(nil, fake, nil, benchmark.Workload{}, benchmark.RunSpec{})

	ev := r.collectSourceEvidence(fake, &adapter.Context{}, "/wt")

	if fake.locateCalls != 1 {
		t.Errorf("采集失败后应退回 LocateHotspots 一次，实际 %d 次", fake.locateCalls)
	}
	if len(ev.Hotspots) != 0 {
		t.Errorf("热点为空时必须保持为空（禁止硬编码兜底），实际 %v", ev.Hotspots)
	}
	if ev.DiagnosticsPath != "" {
		t.Errorf("没有证据能力时不应编造诊断路径，实际 %q", ev.DiagnosticsPath)
	}
}
