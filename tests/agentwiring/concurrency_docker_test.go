package agentwiring

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/jsadapter"
	"rsi-platform/internal/adapter/rustadapter"
	"rsi-platform/internal/agent"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/llm"
	"rsi-platform/internal/optimizer"
)

// 本文件验证并发任务的正确性（默认跳过，需本机 docker + 本地镜像）。
//
// 事故模型：Adapter 是进程级单例，「apply → 实验 → rollback」依赖实例上的快照。
// 两个任务并发跑同一个程序时，A 的 rollback 会清掉 B 的快照 → B 的工程文件永远回不来，
// 且 B 的实验可能测的是基线配置（假数据）。修复：agent.Runner/optimizer.Engine
// 按**适配器实例**加锁，让该临界区串行（不同语言的适配器仍并行）。
//
// 启用：
//   RSI_REAL_DOCKER_IMAGE=<rust 镜像> RSI_REAL_DOCKER_IMAGE_NODE=<node 镜像> \
//     go test -run TestRealDocker_Concurrent -v ./internal/agent/

// runInterval 记录一个任务的事件时间区间（用来观察临界区是否重叠）。
type runInterval struct {
	first, last time.Time
	events      []string
}

func (i *runInterval) span() (time.Time, time.Time) { return i.first, i.last }

// collectInterval 返回一个记录事件时间区间的 observer。
func collectInterval(mu *sync.Mutex) (func(optimizer.Event), *runInterval) {
	iv := &runInterval{}
	return func(e optimizer.Event) {
		mu.Lock()
		defer mu.Unlock()
		now := time.Now()
		if iv.first.IsZero() {
			iv.first = now
		}
		iv.last = now
		iv.events = append(iv.events, e.Role+"/"+e.Stage+": "+e.Message)
	}, iv
}

// TestRealDocker_ConcurrentSameProgramRestoresProjectFiles 覆盖「同程序并发」：
// 两个任务共用同一个 adapter 实例（真实单例形态），必须都完成、都回滚、工程文件干净。
func TestRealDocker_ConcurrentSameProgramRestoresProjectFiles(t *testing.T) {
	image := os.Getenv("RSI_REAL_DOCKER_IMAGE")
	if image == "" {
		t.Skip("未设置 RSI_REAL_DOCKER_IMAGE，跳过并发真机验证")
	}
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("解析仓库根失败: %v", err)
	}
	tomlPath := filepath.Join(repoRoot, "examples", "rust-demo", "Cargo.toml")
	original, err := os.ReadFile(tomlPath)
	if err != nil {
		t.Fatalf("读取 Cargo.toml 失败: %v", err)
	}
	t.Cleanup(func() { _ = os.WriteFile(tomlPath, original, 0o644) })

	stub := newMultiRoleStub(t, filepath.Join(repoRoot, "examples", "rust-demo", "src", "main.rs"))
	defer stub.Close()
	resolver := llm.NewGateway(map[string]llm.Config{llm.RoleDefault: {
		BaseURL: stub.URL + "/v1", APIKey: "stub", Model: "stub", APIFormat: llm.FormatOpenAI,
	}})

	// 关键：两个任务共用**同一个** adapter 实例（bootstrap 单例的真实形态）。
	shared := rustadapter.New()
	newCtx := func() *adapter.Context {
		env := &adapter.Environment{Kind: adapter.EnvDocker, Image: image}
		return &adapter.Context{
			ProgramID:    "rust-demo",
			WorkDir:      repoRoot,
			Build:        &adapter.BuildSpec{SourceDir: filepath.Join("examples", "rust-demo")},
			Environments: &adapter.ProgramEnvironments{Build: env, Runtime: env},
			Configuration: map[string]interface{}{
				"size": 200000, "workers": 4, "iterations": 2,
			},
		}
	}

	var mu sync.Mutex
	intervals := make([]*runInterval, 2)
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			observer, iv := collectInterval(&mu)
			intervals[idx] = iv
			runner := agent.New(resolver, shared, benchmark.NewEngineWithRounds(1),
				benchmark.Workload{ID: "conc-wl"},
				benchmark.RunSpec{TaskID: "task-conc-" + string(rune('A'+idx)), ProgramID: "rust-demo", AdapterID: "rust-adapter"})
			runner.SetObserver(observer)
			_, errs[idx] = runner.Run(&optimizer.Goal{Minimize: []string{"cpu_seconds"}, MaxExperiments: 1}, newCtx())
		}(i)
	}
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("任务 %d 失败（并发任务不应互相破坏）: %v\n事件:\n%s", i+1, err, strings.Join(intervals[i].events, "\n"))
		}
	}
	// 核心断言：并发结束后工程文件必须逐字节恢复，且不留备份。
	after, err := os.ReadFile(tomlPath)
	if err != nil {
		t.Fatalf("读取 Cargo.toml 失败: %v", err)
	}
	if string(after) != string(original) {
		t.Fatalf("并发任务结束后 Cargo.toml 被污染\n--- 任务前 ---\n%s\n--- 任务后 ---\n%s", string(original), string(after))
	}
	if _, statErr := os.Stat(tomlPath + ".rsi-orig"); !os.IsNotExist(statErr) {
		t.Fatalf("不应残留 Cargo.toml.rsi-orig（err=%v）", statErr)
	}
	// 两个任务都应向用户报告「已恢复」。
	for i, iv := range intervals {
		if !hasEvent(iv.events, "已恢复被修改的工程文件") {
			t.Fatalf("任务 %d 缺少「已恢复被修改的工程文件」事件:\n%s", i+1, strings.Join(iv.events, "\n"))
		}
	}
	// 同一实例 → 临界区必须串行（区间不重叠）。
	aStart, aEnd := intervals[0].span()
	bStart, bEnd := intervals[1].span()
	if aStart.Before(bEnd) && bStart.Before(aEnd) {
		t.Fatalf("同一 adapter 实例上的两个任务被并行执行了（锁未生效）：\nA=[%s, %s]\nB=[%s, %s]",
			aStart.Format("15:04:05.000"), aEnd.Format("15:04:05.000"),
			bStart.Format("15:04:05.000"), bEnd.Format("15:04:05.000"))
	}
	t.Logf("两个任务都完成且已串行：A=[%s→%s] B=[%s→%s]",
		aStart.Format("15:04:05.000"), aEnd.Format("15:04:05.000"),
		bStart.Format("15:04:05.000"), bEnd.Format("15:04:05.000"))
}

// TestRealDocker_DifferentProgramsRunInParallel 覆盖「不同程序仍并行」：
// rust-demo（rustadapter）与 js-demo（jsadapter）是两个不同实例 → 临界区必须重叠。
func TestRealDocker_DifferentProgramsRunInParallel(t *testing.T) {
	rustImage := os.Getenv("RSI_REAL_DOCKER_IMAGE")
	nodeImage := os.Getenv("RSI_REAL_DOCKER_IMAGE_NODE")
	if rustImage == "" || nodeImage == "" {
		t.Skip("需要 RSI_REAL_DOCKER_IMAGE 与 RSI_REAL_DOCKER_IMAGE_NODE，跳过跨语言并行验证")
	}
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("解析仓库根失败: %v", err)
	}
	stub := newMultiRoleStub(t, filepath.Join(repoRoot, "examples", "rust-demo", "src", "main.rs"))
	defer stub.Close()
	resolver := llm.NewGateway(map[string]llm.Config{llm.RoleDefault: {
		BaseURL: stub.URL + "/v1", APIKey: "stub", Model: "stub", APIFormat: llm.FormatOpenAI,
	}})

	var mu sync.Mutex
	var wg sync.WaitGroup
	var rustIv, jsIv *runInterval
	errs := make([]error, 2)

	wg.Add(2)
	go func() {
		defer wg.Done()
		env := &adapter.Environment{Kind: adapter.EnvDocker, Image: rustImage}
		ctx := &adapter.Context{
			ProgramID:    "rust-demo",
			WorkDir:      repoRoot,
			Build:        &adapter.BuildSpec{SourceDir: filepath.Join("examples", "rust-demo")},
			Environments: &adapter.ProgramEnvironments{Build: env, Runtime: env},
			Configuration: map[string]interface{}{
				"size": 200000, "workers": 4, "iterations": 2,
			},
		}
		observer, iv := collectInterval(&mu)
		rustIv = iv
		runner := agent.New(resolver, rustadapter.New(), benchmark.NewEngineWithRounds(1),
			benchmark.Workload{ID: "rust-wl"},
			benchmark.RunSpec{TaskID: "task-par-rust", ProgramID: "rust-demo", AdapterID: "rust-adapter"})
		runner.SetObserver(observer)
		_, errs[0] = runner.Run(&optimizer.Goal{Minimize: []string{"cpu_seconds"}, MaxExperiments: 1}, ctx)
	}()
	go func() {
		defer wg.Done()
		env := &adapter.Environment{Kind: adapter.EnvDocker, Image: nodeImage}
		ctx := &adapter.Context{
			ProgramID:    "js-demo",
			WorkDir:      repoRoot,
			Build:        &adapter.BuildSpec{SourceDir: filepath.Join("examples", "js-demo")},
			Environments: &adapter.ProgramEnvironments{Build: env, Runtime: env},
			Configuration: map[string]interface{}{
				"entry": "index.js", "size": 200000, "workers": 4, "rounds": 2,
			},
		}
		observer, iv := collectInterval(&mu)
		jsIv = iv
		runner := agent.New(resolver, jsadapter.New(), benchmark.NewEngineWithRounds(1),
			benchmark.Workload{ID: "js-wl"},
			benchmark.RunSpec{TaskID: "task-par-js", ProgramID: "js-demo", AdapterID: "js-adapter"})
		runner.SetObserver(observer)
		_, errs[1] = runner.Run(&optimizer.Goal{Minimize: []string{"cpu_seconds"}, MaxExperiments: 1}, ctx)
	}()
	wg.Wait()

	if errs[0] != nil {
		t.Fatalf("rust-demo 任务失败: %v\n%s", errs[0], strings.Join(rustIv.events, "\n"))
	}
	if errs[1] != nil {
		t.Fatalf("js-demo 任务失败: %v\n%s", errs[1], strings.Join(jsIv.events, "\n"))
	}

	// 不同实例 → 临界区必须重叠（否则说明锁被做成了全局串行）。
	rStart, rEnd := rustIv.span()
	jStart, jEnd := jsIv.span()
	if !rStart.Before(jEnd) || !jStart.Before(rEnd) {
		t.Fatalf("不同语言的程序被串行化了（锁粒度太粗）：\nrust=[%s, %s]\njs  =[%s, %s]",
			rStart.Format("15:04:05.000"), rEnd.Format("15:04:05.000"),
			jStart.Format("15:04:05.000"), jEnd.Format("15:04:05.000"))
	}
	t.Logf("跨语言并行成立：rust=[%s→%s] js=[%s→%s]",
		rStart.Format("15:04:05.000"), rEnd.Format("15:04:05.000"),
		jStart.Format("15:04:05.000"), jEnd.Format("15:04:05.000"))
	_ = time.Now
}
