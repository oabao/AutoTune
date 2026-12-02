package jsadapter

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
)

// 本文件覆盖 T02 新增的 js 侧接线（jsadapter.go 第 468~590 行）：
//
//	A. ServeHandleOf   —— 键必须与 Start / Stop / HealthCheck 完全一致（serveKey）；
//	B. LoadDriver      —— 返回 jsProbeDriver、打 GET /、声明指标被筛成内置通路子集；
//	C. VerifyProbe     —— 六个分支各自给出**可区分**的错误（serve 模式唯一的正确性判据）；
//	D. probeBodyHint   —— 错误信息里的响应体截断；
//	E. builtinMetricNamesOf —— Manifest 指标筛选与顺序；
//	F. js-demo serve 响应体的确定性（源码级守卫，不依赖 docker）。
//
// 为什么这些必须单测而不是只靠真机：
//   - 键不一致的症状是「Start 成功却取不到句柄」，真机上表现为随机的「句柄为空」，
//     排查成本极高，但构造起来只需要一次 map 写入；
//   - VerifyProbe 的六个分支如果只判 err != nil，把 (e) 写成返回 (c) 的错误也照样绿，
//     而它们对应的是完全不同的现场（占位实现 / 算错了 / 老版本程序）。

// ---- A. ServeHandleOf ----

// TestServeHandleOf_KeyIsServeKey 钉住「键与 Start 写入时用的键一致」这条契约。
//
// 构造方式：平台层的 Start 把句柄写进 a.serves[serveKey(ctx)]（jsadapter.go:223）。
// 本用例用同一个 serveKey(ctx) 手工登记句柄，再验证 ServeHandleOf 能取到——
// 若实现改用了别的键（例如只用 ctx.WorkDir、或忘了拼 programID），这里立刻取不到。
// 之所以不依赖真跑的 Start：本用例要证的是**键的算法一致**，真机启动会引入
// node / docker 依赖，反而把判据埋进环境问题里（真机链路另有专门用例覆盖）。
func TestServeHandleOf_KeyIsServeKey(t *testing.T) {
	dir := t.TempDir()
	ctx := &adapter.Context{ProgramID: "js-demo", WorkDir: dir}
	a := New()

	// ① 从未启动：必须返回 nil（而不是「猜一个」或 panic）。
	if h := a.ServeHandleOf(ctx); h != nil {
		t.Fatalf("未启动时应返回 nil，实际: %+v", h)
	}

	// ② 按 Start 的写入方式登记同一个键 → 必须取到同一个句柄。
	handle := &adapter.ServeHandle{Kind: adapter.EnvLocal, Key: serveKey(ctx), PID: 4242}
	a.mu.Lock()
	a.serves = map[string]*adapter.ServeHandle{serveKey(ctx): handle}
	a.mu.Unlock()
	if h := a.ServeHandleOf(ctx); h != handle {
		t.Fatalf("用 serveKey(ctx) 登记的句柄必须能取到（Start 成功却取不到句柄是最难排的接线缺陷）")
	}

	// ③ 同一个 workDir、不同 programID → 必须是不同的键，取不到对方的句柄。
	// 这条防的是「键只用 workDir」：单仓库多入口时两个程序会互相顶掉对方的句柄。
	otherProgram := &adapter.Context{ProgramID: "js-demo-sibling", WorkDir: dir}
	if h := a.ServeHandleOf(otherProgram); h != nil {
		t.Fatalf("programID 不同必须视为不同实例（键里含 programID），实际取到了 %+v", h)
	}

	// ④ 同一个 programID、不同 workDir → 同样取不到。
	otherDir := &adapter.Context{ProgramID: "js-demo", WorkDir: t.TempDir()}
	if h := a.ServeHandleOf(otherDir); h != nil {
		t.Fatalf("workDir 不同必须视为不同实例，实际取到了 %+v", h)
	}

	// ⑤ 指向同一目录但写法不同（相对 vs 绝对 / 末尾斜杠）必须归一成同一个键。
	// serveKey 用 filepath.Abs 归一，本断言把这条性质锁在 ServeHandleOf 层面。
	sameDirDifferentForm := &adapter.Context{ProgramID: "js-demo", WorkDir: dir + "/"}
	if h := a.ServeHandleOf(sameDirDifferentForm); h != handle {
		t.Fatalf("末尾斜杠不应改变键（serveKey 会 Abs 归一），实际: %+v", h)
	}
}

// TestServeHandleOf_EmptyWorkDirNeverGuesses 钉住「不像 HealthCheck 那样猜唯一实例」。
//
// HealthCheck 在 ctx 未声明 workDir 且只有一个实例时会回答那个实例（healthTarget）；
// ServeHandleOf **不能**这样做：平台层拿句柄是为了对它发压测、读 cgroup、停容器，
// 猜错实例的代价是把 A 候选的指标记到 B 候选头上。宁可返回 nil 让调用方报错。
func TestServeHandleOf_EmptyWorkDirNeverGuesses(t *testing.T) {
	a := New()
	dir := t.TempDir()
	ctx := &adapter.Context{ProgramID: "js-demo", WorkDir: dir}
	a.mu.Lock()
	a.serves = map[string]*adapter.ServeHandle{
		serveKey(ctx): {Kind: adapter.EnvLocal, Key: serveKey(ctx), PID: 1},
	}
	a.mu.Unlock()

	if h := a.ServeHandleOf(nil); h != nil {
		t.Fatalf("nil ctx 必须返回 nil（不可猜测唯一实例），实际: %+v", h)
	}
	if h := a.ServeHandleOf(&adapter.Context{ProgramID: "js-demo"}); h != nil {
		t.Fatalf("未声明 workDir 必须返回 nil（不可猜测唯一实例），实际: %+v", h)
	}
	// 对照：HealthCheck 的语义确实不同（唯一实例时它会回答），说明两者是刻意分开的。
	if target := a.healthTarget(""); target == nil {
		t.Fatalf("对照断言失败：HealthCheck 用在唯一实例上应有兜底（healthTarget 应返回它）")
	}
}

// ---- B. LoadDriver ----

// TestLoadDriver_ReturnsJSProbeDriverForRootPath 覆盖任务清单第 4 项的三条断言。
func TestLoadDriver_ReturnsJSProbeDriverForRootPath(t *testing.T) {
	a := New()
	ctx := &adapter.Context{ProgramID: "js-demo", WorkDir: t.TempDir()}
	driver := a.LoadDriver(ctx)
	if driver == nil {
		t.Fatal("LoadDriver 不能返回 nil（否则该适配器无法进入 serve 候选集合）")
	}

	// ① 必须是 jsProbeDriver（而不是裸的内置 HTTP 驱动）。
	// 类型断言失败的后果很严重：内置驱动只判「响应体非空」，等于把 js 的业务正确性
	// 门禁整体关掉，而「HTTP 200 + 空壳」正是设计文档记录过的真实事故形态。
	probe, ok := driver.(jsProbeDriver)
	if !ok {
		t.Fatalf("必须返回 jsProbeDriver（承载 js 的业务正确性判据），实际类型: %T", driver)
	}
	if probe.LoadDriver == nil {
		t.Fatal("jsProbeDriver 内嵌的通用驱动不能为空（BuildLoadPlan / ProbePath 要靠它）")
	}

	// ② 压测入口与探针路径都是 "/"（不是 /healthz）。
	// /healthz 只回答「进程活着」，打它做压测等于测空 handler，也判不出业务正确性。
	if got := driver.ProbePath(ctx); got != "/" {
		t.Fatalf("探针路径必须是 /（真跑一次完整负载），实际 %q", got)
	}
	plan, err := driver.BuildLoadPlan(ctx, adapter.LoadSpec{DurationSeconds: 1, Concurrency: 2})
	if err != nil {
		t.Fatalf("BuildLoadPlan 失败: %v", err)
	}
	if plan == nil || strings.TrimSpace(plan.Command) == "" {
		t.Fatalf("BuildLoadPlan 返回空命令: %+v", plan)
	}
	if !strings.Contains(plan.Command, "-url {{target}}/") ||
		strings.Contains(plan.Command, "-url {{target}}/healthz") {
		t.Fatalf("压测目标必须是 {{target}}/，实际命令: %s", plan.Command)
	}
	if !strings.Contains(plan.Command, "-method GET") {
		t.Fatalf("方法必须是 GET，实际命令: %s", plan.Command)
	}
	// ③ DeclaredMetrics 只含内置通路能产出的名字 —— 见下一条用例（行为断言更有力）。
}

// TestLoadDriver_DeclaredMetricsFilteredToBuiltin 验证 Manifest 指标被筛过再传给驱动。
//
// 断言方式是**行为**而非读字段（HTTPLoadOptions 在 adapter 包内私有）：
// js Manifest 声明了 latency_ms / memory_bytes / wall_ms（once 语义，程序自报），
// 若原样传给内置驱动，BuildLoadPlan 会以 ErrUnsupportedSupplementalMetric 拒绝整条链路。
// 因此「BuildLoadPlan 不报错」本身就是「筛选生效」的证明；再用反例锁住守卫仍然有效。
func TestLoadDriver_DeclaredMetricsFilteredToBuiltin(t *testing.T) {
	a := New()
	ctx := &adapter.Context{ProgramID: "js-demo", WorkDir: t.TempDir()}

	if _, err := a.LoadDriver(ctx).BuildLoadPlan(ctx, adapter.LoadSpec{DurationSeconds: 1}); err != nil {
		t.Fatalf("Manifest 里的 once 语义指标必须被筛掉，否则 serve 链路会被内置驱动整条拒绝: %v", err)
	}

	// 反例：把未筛选的 Manifest 指标名原样交给内置驱动 → 必须报明确的错误。
	// 这条同时证明「筛选」不是「校验被关掉」：守卫本身仍在，只是不再误伤 once 指标。
	raw := make([]string, 0, len(a.Describe().MetricSchemas))
	for _, schema := range a.Describe().MetricSchemas {
		raw = append(raw, schema.Name)
	}
	unfiltered := adapter.NewHTTPLoadDriver(adapter.HTTPLoadOptions{
		Method:          "GET",
		Path:            "/",
		DeclaredMetrics: raw,
	})
	if _, err := unfiltered.BuildLoadPlan(ctx, adapter.LoadSpec{DurationSeconds: 1}); err == nil {
		t.Fatalf("未筛选的 Manifest 指标必须被内置驱动拒绝（守卫仍然有效），实际却成功了；指标: %v", raw)
	}
}

// ---- C. VerifyProbe ----

// TestJSProbeDriverVerifyProbe_Branches 覆盖六个分支，并断言错误信息**互相可区分**。
//
// ★ 每条都必须断言特征子串，而不是只判 err != nil：
// 六个分支对应六种完全不同的现场（底层拒绝 / 不是 JSON / 老版本程序缺字段 /
// 真算错了 / 占位实现返回空 checksum / 正常），只判 err != nil 的话，
// 将来把「checksum 为空」误写成返回「缺少 correctness 字段」也照样绿，
// 而排障的人会被错误文案带去改错的地方。
func TestJSProbeDriverVerifyProbe_Branches(t *testing.T) {
	a := New()
	driver := a.LoadDriver(&adapter.Context{ProgramID: "js-demo"}).(jsProbeDriver)
	ctx := &adapter.Context{ProgramID: "js-demo"}

	cases := []struct {
		name string
		body string
		// want 是本分支必须出现的特征子串。
		want string
		// forbid 是**其他**分支的特征子串：出现即说明分支串味了。
		forbid []string
	}{
		{
			name: "底层驱动先拒绝：空响应体",
			body: "",
			// 底层（内置驱动）的判据必须优先返回：空体连 JSON 都不是，
			// 报「不是合法的 JSON 对象」会把排障方向带向程序逻辑，而真因是代理没接上。
			want:   "探针响应体为空",
			forbid: []string{"不是合法的 JSON 对象", "缺少 correctness 字段", "checksum 为空"},
		},
		{
			name:   "底层驱动先拒绝：全空白响应体",
			body:   "  \n\t ",
			want:   "全是空白字符",
			forbid: []string{"不是合法的 JSON 对象", "缺少 correctness 字段"},
		},
		{
			name:   "非 JSON 响应",
			body:   "not json",
			want:   "不是合法的 JSON 对象",
			forbid: []string{"缺少 correctness 字段", "correctness=false", "checksum 为空"},
		},
		{
			name:   "缺 correctness 字段（老版本 / 占位实现）",
			body:   `{"status":"ok","workers":4}`,
			want:   "缺少 correctness 字段",
			forbid: []string{"不是合法的 JSON 对象", "correctness=false", "checksum 为空"},
		},
		{
			name:   "correctness=false（真算错了）",
			body:   `{"status":"ok","correctness":false,"checksum":"abc"}`,
			want:   "correctness=false",
			forbid: []string{"不是合法的 JSON 对象", "缺少 correctness 字段", "checksum 为空"},
		},
		{
			name:   "correctness=true 但 checksum 为空（疑似占位实现）",
			body:   `{"status":"ok","correctness":true,"checksum":"  "}`,
			want:   "checksum 为空",
			forbid: []string{"不是合法的 JSON 对象", "缺少 correctness 字段", "correctness=false"},
		},
		{
			name:   "全部合法（js-demo 的真实响应形态）",
			body:   `{"status":"ok","correctness":true,"checksum":"abc123","workers":4,"size":100000}`,
			want:   "",
			forbid: []string{"探针响应体为空", "不是合法的 JSON 对象", "缺少 correctness 字段", "correctness=false", "checksum 为空"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := driver.VerifyProbe(ctx, []byte(tc.body))
			if tc.want == "" {
				if err != nil {
					t.Fatalf("合法响应不应报错，实际: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("必须报错（缺了这条判据等于把 serve 模式的正确性门禁关掉）")
			}
			msg := err.Error()
			if !strings.Contains(msg, tc.want) {
				t.Fatalf("错误信息应包含 %q，实际: %s", tc.want, msg)
			}
			for _, bad := range tc.forbid {
				if strings.Contains(msg, bad) {
					t.Fatalf("错误信息串味：本分支不该出现 %q（排障方向会被带偏），实际: %s", bad, msg)
				}
			}
		})
	}
}

// TestJSProbeDriverVerifyProbe_RejectsHealthzPayload 是「探针不能打 /healthz」的守卫。
//
// /healthz 的响应体是 {"status":"ok","workers":N}，它满足「HTTP 200 + 非空 JSON」，
// 但**不含任何业务语义**。本用例证明：若有人把 serveProbePath 改回 /healthz，
// VerifyProbe 会立刻在这条真机同形态的载荷上失败，而不是静默放过。
func TestJSProbeDriverVerifyProbe_RejectsHealthzPayload(t *testing.T) {
	driver := New().LoadDriver(nil).(jsProbeDriver)
	err := driver.VerifyProbe(nil, []byte(`{"status":"ok","workers":4}`))
	if err == nil {
		t.Fatal("/healthz 的响应体必须被判失败（这正是把压测打到 / 而不是 /healthz 的理由）")
	}
	if !strings.Contains(err.Error(), "缺少 correctness 字段") {
		t.Fatalf("失败原因应指出缺少业务自校验字段，实际: %v", err)
	}
}

// ---- D. probeBodyHint ----

// TestProbeBodyHint 校验错误信息里的响应体截断（排障可用性与日志体积的取舍）。
func TestProbeBodyHint(t *testing.T) {
	short := `{"status":"ok"}`
	if got := probeBodyHint([]byte(short)); got != short {
		t.Fatalf("不超过 200 字节时应原样返回，实际: %q", got)
	}
	// 恰好 200 字节：不该加省略号（边界 200 属于「不超长」）。
	exact := strings.Repeat("x", 200)
	if got := probeBodyHint([]byte(exact)); got != exact {
		t.Fatalf("恰好 200 字节应原样返回（长度 %d ≠ 期望 200）", len(got))
	}
	// 201 字节：必须截到 200 字节并标记省略。
	long := strings.Repeat("y", 300)
	got := probeBodyHint([]byte(long))
	if !strings.HasSuffix(got, "…") {
		t.Fatalf("超长响应体应带省略号，实际: %q", got)
	}
	if body := strings.TrimSuffix(got, "…"); len(body) != 200 {
		t.Fatalf("应精确截到 200 字节，实际 %d 字节", len(body))
	}
	// 空响应体：返回空串而不是省略号（错误信息里不该出现误导性的「…」）。
	if got := probeBodyHint(nil); got != "" {
		t.Fatalf("空响应体应返回空串，实际: %q", got)
	}
}

// ---- E. builtinMetricNamesOf ----

// TestBuiltinMetricNamesOf 覆盖 nil / 混合筛选 / 顺序保持。
//
// ★ 顺序必须保持 Manifest 原序：DeclaredMetrics 会进压测命令的语义判定与
// 用户可见的声明列表，顺序漂移会让「同一份 Manifest 两次跑出不同命令」，
// 也让 diff 类排障变噪。
func TestBuiltinMetricNamesOf(t *testing.T) {
	if got := builtinMetricNamesOf(nil); got != nil {
		t.Fatalf("nil Manifest 应返回 nil（调用方据此跳过筛选），实际: %v", got)
	}

	mixed := &adapter.Manifest{MetricSchemas: []adapter.MetricSchema{
		{Name: "throughput"},        // 内置
		{Name: "latency_ms"},        // once 语义 → 筛掉
		{Name: "cpu_seconds"},       // 内置
		{Name: "memory_bytes"},      // once 语义 → 筛掉
		{Name: "wall_ms"},           // once 语义 → 筛掉
		{Name: "latency_p99_ms"},    // 内置
		{Name: " throughput "},      // 带空白但仍是内置（TrimSpace 判定），原样保留
		{Name: "custom_business_k"}, // 自定义 → 筛掉
		{Name: ""},                  // 空名 → 筛掉
	}}
	want := []string{"throughput", "cpu_seconds", "latency_p99_ms", " throughput "}
	got := builtinMetricNamesOf(mixed)
	if len(got) != len(want) {
		t.Fatalf("应筛出 %d 个内置指标，实际 %d 个: %v", len(want), len(got), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("第 %d 个指标应为 %q（保持 Manifest 原序），实际 %q；完整结果: %v", i, want[i], got[i], got)
		}
	}

	// 真实 Manifest：js 只声明了 5 个指标，其中内置通路能产出的恰好是
	// throughput + cpu_seconds（latency_ms / memory_bytes / wall_ms 都要被筛掉）。
	real := builtinMetricNamesOf(New().Describe())
	if strings.Join(real, ",") != "throughput,cpu_seconds" {
		t.Fatalf("js Manifest 筛选结果应为 [throughput cpu_seconds]，实际: %v", real)
	}
}

// ---- F. js-demo serve 响应体的确定性（源码级守卫）----

// TestJSDemoServeResponseOmitsMeasurements 守住「serve 探针响应体只含确定性字段」。
//
// # 为什么这条守卫必须存在且不能依赖 docker
//
// serve 模式的正确性门禁是 benchmark.checkServeProbe 的**逐字节比较**（设计 F-补3 第 2 条：
// 同参数连续两次请求的 body 必须字节完全相同）。js-demo 的 `GET /` 每次真跑一次负载，
// 只要响应体里混进任何一个测量值（throughput / latency_ms / cpu_seconds / memory_bytes /
// heap_used_bytes），两次 body 就必然不同 ⇒ 候选被判 CORRECTNESS_FAILED ⇒
// **一个采样窗口都采不到**（不是「数据不准」，是「一次都不跑」）。
//
// 这个缺陷真红过一次（真机用例 TestRealJSServeEvalChainOnJSDemo 里记录了完整现象）。
// 但真机用例需要 RSI_REAL_DOCKER=1 + node 镜像 + 压测器产物，默认 `go test ./...` 会 SKIP，
// 守不住日常提交。因此这里在**源码层面**再加一道不依赖任何外部环境的守卫：
// 读取 examples/js-demo/index.js，定位 serve 分支的成功响应体对象字面量并断言字段集合。
//
// # 为什么用「锚点 + 报错」而不是宽松的正则
//
// 锚点找不到时必须 Fatalf（而不是跳过）：锚点失效意味着 demo 的响应体写法变了，
// 此时守卫已经失去判定能力。静默放过就等于把门禁关掉——这正是 VerifyProbe 反例
// （return nil）禁止的同一类错误。
func TestJSDemoServeResponseOmitsMeasurements(t *testing.T) {
	source, err := os.ReadFile(filepath.Join("..", "..", "..", "examples", "js-demo", "index.js"))
	if err != nil {
		t.Fatalf("读取 examples/js-demo/index.js 失败（守卫依赖它，不能静默跳过）: %v", err)
	}
	text := string(source)

	// 锚点 1：serve 分支里「成功响应体」字面量的起点。
	const successAnchor = "result.status === 'ok' ? 200 : 500,"
	// 锚点 2：对象字面量的收尾（writeJSON 调用结束）。
	const payloadEndAnchor = "}),"

	start := strings.Index(text, successAnchor)
	if start < 0 {
		t.Fatalf("在 index.js 里找不到 serve 成功响应体的锚点 %q：响应体的写法可能已重构，"+
			"请更新本守卫的锚点后重跑（不要让这条守卫静默失效）", successAnchor)
	}
	rest := text[start:]
	end := strings.Index(rest, payloadEndAnchor)
	if end < 0 {
		t.Fatalf("找不到响应体字面量收尾锚点 %q（同上，锚点需随重构更新）", payloadEndAnchor)
	}
	payload := rest[:end]

	// ① 非确定性字段一律不得出现：它们是「每次请求都不同」的测量值，是 body 不确定的唯一来源。
	forbidden := []string{"throughput", "latency_ms", "cpu_seconds", "memory_bytes", "heap_used_bytes", "wall_ms"}
	for _, name := range forbidden {
		if strings.Contains(payload, name+":") {
			t.Errorf("serve 响应体里出现了测量字段 %q：两次 GET / 的 body 会因此不同字节，"+
				"平台的确定性判据必然失败、候选一个采样窗口都采不到。\n测量值应走 once/bench 模式的 stdout，或由平台压测客户端产出。\n实际响应体字面量:\n%s",
				name, payload)
		}
	}

	// ② 业务自校验字段必须在：探针要能判「长驻实例算得对不对」，靠的就是这两个。
	// 缺了它们 VerifyProbe 会以「缺少 correctness 字段」拒绝，serve 评测同样跑不起来。
	for _, name := range []string{"correctness", "checksum"} {
		if !strings.Contains(payload, name+":") {
			t.Errorf("serve 响应体必须带业务自校验字段 %q（VerifyProbe 的唯一判据）\n实际响应体字面量:\n%s", name, payload)
		}
	}

	// ③ 反作弊：确定性不能靠「返回常量」骗过去——响应体必须来自 runWorkload 的真实结果。
	// 否则 checksum 恒定、correctness 恒定，但服务其实什么都没算（空壳）。
	handlerStart := strings.Index(text, "function serveHandler(")
	handlerEnd := strings.Index(text, "function serve(")
	if handlerStart < 0 || handlerEnd <= handlerStart {
		t.Fatalf("定位 serveHandler 失败（锚点需随重构更新）")
	}
	handler := text[handlerStart:handlerEnd]
	if !strings.Contains(handler, "runWorkload(size, workers, rounds)") {
		t.Errorf("GET / 必须每次真跑一次负载（runWorkload），否则「确定性」是靠返回常量骗来的空壳")
	}

	// ④ once/bench 模式的 stdout 仍须带齐测量值：serve 模式去掉测量值不等于程序不再测量。
	// 这条防的是「为了让 serve 探针确定性，把 runWorkload 的指标整体删掉」这种过度修复。
	if !strings.Contains(text, "emit(await runWorkload(size, workers, rounds));") {
		t.Errorf("once/bench 模式必须仍输出完整结果（含测量值）：serve 探针只回确定性字段，" +
			"不代表程序不测量，测量值走 stdout")
	}
}
