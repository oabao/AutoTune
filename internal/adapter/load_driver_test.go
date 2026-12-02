package adapter

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

// 本文件覆盖 T01 的压测驱动契约（零领域词汇）：
//   - LoadDriverOf 的三态能力判定（不实现 / 实现但返回 nil / 实现且返回驱动）；
//   - RSI_LOAD_RESULT 协议解析（只认最后一行、schema 校验、失败分支）；
//   - LowerIsBetterMap 的方向表构造（唯一来源：MetricSchema.LowerIsBetter）；
//   - ★ 强制契约的 godoc 存在性（F3 裁决要求逐字保留，用测试钉住，避免后续被「精简」掉）。

// stubAdapter 是只实现 Describe 的空适配器：其余方法由嵌入的 Adapter 接口提供，
// 本文件的用例不会调到它们（LoadDriverOf 只做类型断言 + 调用 LoadDriver）。
type stubAdapter struct {
	Adapter
	driver LoadDriver
}

// Describe 实现 Adapter（返回一个最小清单）。
func (s *stubAdapter) Describe() *Manifest { return &Manifest{AdapterID: "stub"} }

// LoadDriver 实现 LoadDriverProvider。
func (s *stubAdapter) LoadDriver(_ *Context) LoadDriver { return s.driver }

// 注：不实现 LoadDriverProvider 的适配器形态直接复用 rollback_test.go 里的
// plainAdapter（只嵌入 Adapter 接口），避免同一个概念两处定义。

// stubLoadDriver 是最小驱动实现（只为类型断言与接口形状服务）。
type stubLoadDriver struct {
	plan *LoadPlan
}

// BuildLoadPlan 实现 LoadDriver。
func (d *stubLoadDriver) BuildLoadPlan(_ *Context, spec LoadSpec) (*LoadPlan, error) {
	if d.plan != nil {
		return d.plan, nil
	}
	return &LoadPlan{Command: "{{loadgen}} -url {{target}}", Protocol: LoadProtocolV1}, nil
}

// ProbePath 实现 LoadDriver。
func (d *stubLoadDriver) ProbePath(_ *Context) string { return "/" }

// VerifyProbe 实现 LoadDriver（这里返回 nil 仅因为它是测试桩，不是生产实现——
// 生产实现返回 nil 等于关掉正确性门禁，见 LoadDriver 的强制契约）。
func (d *stubLoadDriver) VerifyProbe(_ *Context, _ []byte) error { return nil }

// TestLoadDriverOf_ThreeStates 覆盖三态能力矩阵：
// 不实现接口 / 实现但返回 nil → (nil,false)；实现且返回驱动 → (driver,true)。
func TestLoadDriverOf_ThreeStates(t *testing.T) {
	driver := &stubLoadDriver{}

	if got, ok := LoadDriverOf(nil, nil); ok || got != nil {
		t.Fatalf("nil 适配器应返回 (nil,false)，实际: (%v,%v)", got, ok)
	}
	if got, ok := LoadDriverOf(&plainAdapter{}, nil); ok || got != nil {
		t.Fatalf("未实现 LoadDriverProvider 应返回 (nil,false)，实际: (%v,%v)", got, ok)
	}
	if got, ok := LoadDriverOf(&stubAdapter{}, nil); ok || got != nil {
		t.Fatalf("LoadDriver 返回 nil 应返回 (nil,false)，实际: (%v,%v)", got, ok)
	}
	got, ok := LoadDriverOf(&stubAdapter{driver: driver}, nil)
	if !ok || got == nil {
		t.Fatalf("实现了 LoadDriver 且返回驱动应得到 (driver,true)，实际: (%v,%v)", got, ok)
	}
	if got != driver {
		t.Fatalf("应返回同一个驱动实例")
	}
}

// TestLowerIsBetterMap 校验方向表只收录 LowerIsBetter=true 的指标，且 nil 清单安全。
func TestLowerIsBetterMap(t *testing.T) {
	manifest := &Manifest{
		MetricSchemas: []MetricSchema{
			{Name: "latency_p99_ms", LowerIsBetter: true},
			{Name: "throughput", LowerIsBetter: false},
			{Name: "cpu_seconds", LowerIsBetter: true},
			{Name: "  ", LowerIsBetter: true}, // 空名必须被跳过（否则表里出现空键）
		},
	}
	got := LowerIsBetterMap(manifest)
	if len(got) != 2 {
		t.Fatalf("应只收录 2 个越低越好的指标，实际: %v", got)
	}
	for _, name := range []string{"latency_p99_ms", "cpu_seconds"} {
		if !got[name] {
			t.Fatalf("指标 %s 应为越低越好，实际表: %v", name, got)
		}
	}
	if got["throughput"] {
		t.Fatalf("throughput 是越高越好的指标，不应出现在方向表里: %v", got)
	}

	empty := LowerIsBetterMap(nil)
	if empty == nil {
		t.Fatalf("nil 清单应返回非 nil 的空表（调用方可直接复用）")
	}
	if len(empty) != 0 {
		t.Fatalf("nil 清单应得到空表，实际: %v", empty)
	}
}

// TestParseLoadReportLine_TakesLastResultLine 校验「只认最后一行」与干扰行容忍。
func TestParseLoadReportLine_TakesLastResultLine(t *testing.T) {
	output := strings.Join([]string{
		"loadgen starting, concurrency=8",
		`RSI_LOAD_RESULT:{"schema":"rsi.load.v1","window_seconds":1,"throughput":1,"latency_ms":{"mean":99}}`,
		"retrying window (previous attempt aborted)",
		`RSI_LOAD_RESULT:{"schema":"rsi.load.v1","window_seconds":8,"requests":800,"errors":4,"throughput":100,"error_rate":0.005,"latency_ms":{"mean":1.5,"p99":9.5},"extra":{"cpu_seconds":0.5}}`,
		"done",
	}, "\n")
	report, err := parseLoadReportLine(output, LoadProtocolV1)
	if err != nil {
		t.Fatalf("应解析成功，实际错误: %v", err)
	}
	if report.WindowSeconds != 8 || report.Requests != 800 || report.Errors != 4 {
		t.Fatalf("应取最后一行的载荷，实际: %+v", report)
	}
	if report.Throughput != 100 || report.ErrorRate != 0.005 {
		t.Fatalf("吞吐 / 错误率解析错误: %+v", report)
	}
	if got := report.LatencyMS["p99"]; got != 9.5 {
		t.Fatalf("分位解析错误: %v", report.LatencyMS)
	}
	if got := report.Extra["cpu_seconds"]; got != 0.5 {
		t.Fatalf("自定义指标解析错误: %v", report.Extra)
	}
}

// TestParseLoadReportLine_Failures 覆盖协议失败分支。
func TestParseLoadReportLine_Failures(t *testing.T) {
	cases := []struct {
		name    string
		output  string
		wantSub string
	}{
		{name: "缺少结果行", output: "loadgen: connection refused\n", wantSub: LoadResultPrefix},
		{name: "JSON 非法", output: "RSI_LOAD_RESULT:{oops", wantSub: "JSON 解析失败"},
		{name: "缺少 schema", output: `RSI_LOAD_RESULT:{"window_seconds":8}`, wantSub: "缺少 schema"},
		{name: "schema 不匹配", output: `RSI_LOAD_RESULT:{"schema":"rsi.load.v9"}`, wantSub: "协议版本不匹配"},
		{name: "空输出", output: "", wantSub: LoadResultPrefix},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseLoadReportLine(tc.output, LoadProtocolV1)
			if err == nil {
				t.Fatalf("应返回错误")
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Fatalf("错误信息应包含 %q，实际: %v", tc.wantSub, err)
			}
		})
	}
}

// TestParseLoadReportLine_DefaultsProtocol 校验 protocol 为空时按 rsi.load.v1 处理。
func TestParseLoadReportLine_DefaultsProtocol(t *testing.T) {
	report, err := parseLoadReportLine(`RSI_LOAD_RESULT:{"schema":"rsi.load.v1"}`, "")
	if err != nil {
		t.Fatalf("空 protocol 应回落 rsi.load.v1，实际错误: %v", err)
	}
	if report.Schema != LoadProtocolV1 {
		t.Fatalf("schema 解析错误: %+v", report)
	}
}

// TestLoadReportJSONContract 钉住协议字段名：客户端（T04 的 rsi-loadgen）按此 JSON 输出，
// 字段名一旦漂移，平台将静默取到零值（吞吐恒 0），必须在契约层锁住。
func TestLoadReportJSONContract(t *testing.T) {
	report := LoadReport{
		Schema:        LoadProtocolV1,
		WindowSeconds: 8,
		Requests:      100,
		Errors:        1,
		Throughput:    12.5,
		ErrorRate:     0.01,
		LatencyMS:     map[string]float64{"mean": 1, "p50": 1, "p90": 2, "p95": 3, "p99": 4, "max": 5},
		Extra:         map[string]float64{"cpu_seconds": 0.5},
		Error:         "",
	}
	blob, err := json.Marshal(report)
	if err != nil {
		t.Fatalf("序列化失败: %v", err)
	}
	for _, key := range []string{
		`"schema"`, `"window_seconds"`, `"requests"`, `"errors"`, `"throughput"`,
		`"error_rate"`, `"latency_ms"`, `"extra"`,
	} {
		if !strings.Contains(string(blob), key) {
			t.Fatalf("协议 JSON 缺少字段 %s: %s", key, string(blob))
		}
	}
	// omitempty：空 Error 不应出现在载荷里（否则平台会把「无错误」误判为失败）。
	if strings.Contains(string(blob), `"error"`) {
		t.Fatalf("空 Error 应被省略: %s", string(blob))
	}
}

// TestTailBytes 校验尾部截断（错误信息只带末尾一段）。
func TestTailBytes(t *testing.T) {
	if got := tailBytes("abcdef", 3); got != "def" {
		t.Fatalf("应取末尾 3 字节，实际: %q", got)
	}
	if got := tailBytes("abc", 10); got != "abc" {
		t.Fatalf("未超长时应原样返回，实际: %q", got)
	}
	if got := tailBytes("abcdef", 0); got != "abcdef" {
		t.Fatalf("max<=0 应返回全部，实际: %q", got)
	}
	long := strings.Repeat("x", loadResultTailBytes+100) + "TAIL"
	got := tailBytes(long, loadResultTailBytes)
	if len(got) != loadResultTailBytes || !strings.HasSuffix(got, "TAIL") {
		t.Fatalf("应精确截到 %d 字节且保留尾部，实际长度 %d", loadResultTailBytes, len(got))
	}
}

// TestLoadDriverContractDocIsPresent 是本任务的「防精简」守卫。
//
// F3 裁决要求 LoadDriver 的 godoc 逐字包含强制契约（尤其是「反例（禁止）」与
// 「Code review 必查」）。godoc 是 Adapter 作者唯一的契约入口，被顺手精简掉
// 就等于把「VerifyProbe 是唯一正确性判据」这条约定交给口头传承。
func TestLoadDriverContractDocIsPresent(t *testing.T) {
	source, err := os.ReadFile("load_driver.go")
	if err != nil {
		t.Fatalf("读取 load_driver.go 失败: %v", err)
	}
	text := string(source)
	required := []string{
		"★ 强制契约（F3 裁决，必须有这段 godoc，不许删）",
		"serve 模式下平台**不会**调用 Adapter.ValidateCorrectness",
		"VerifyProbe 是\n//\tserve 模式下**唯一**的业务正确性判据",
		"反例（禁止）：VerifyProbe 直接 return nil",
		"Code review 必查",
	}
	for _, want := range required {
		if !strings.Contains(text, want) {
			t.Fatalf("LoadDriver 的强制契约 godoc 缺少片段：%q", want)
		}
	}
}

// TestLoadPlanNoHostPathContract 校验「容器命令里绝不出现宿主绝对路径」这条约束
// 在契约层的表达：LoadPlan.Command 由驱动产出，平台替换占位符时只引入
// 容器内相对路径与 http://host:port。
func TestLoadPlanNoHostPathContract(t *testing.T) {
	hostWorkDir := t.TempDir()
	dockerEnv := &Environment{Kind: EnvDocker, Image: "alpine:3", WorkDir: "/rsi/work"}
	// 隔离内置产物：本用例只测 RSI_LOADGEN_BIN 的兜底路径，
	// 仓库里真实存在的 bin/ 会让产物选择器接管（那是另一个用例的事）。
	t.Setenv(LoadgenDirEnv, t.TempDir())
	t.Setenv("RSI_LOADGEN_BIN", hostWorkDir+"/bin/rsi-loadgen")
	resolved, err := resolveLoadgenCommand(dockerEnv, hostWorkDir)
	if err != nil {
		t.Fatalf("work_dir 之内的路径应可表达，实际错误: %v", err)
	}
	if strings.HasPrefix(resolved.Command, hostWorkDir) {
		t.Fatalf("容器内命令不得含宿主绝对路径，实际: %q", resolved.Command)
	}
	if resolved.Command != "./bin/rsi-loadgen" {
		t.Fatalf("应转为相对 work_dir 的容器内路径，实际: %q", resolved.Command)
	}
	if len(resolved.Mounts) != 0 {
		t.Fatalf("兜底路径不额外挂载（work_dir 已经覆盖它），实际: %v", resolved.Mounts)
	}

	// work_dir 之外的路径无法表达 → 可操作错误（而不是把宿主路径塞进命令）。
	t.Setenv("RSI_LOADGEN_BIN", "/opt/rsi/bin/rsi-loadgen")
	if _, err := resolveLoadgenCommand(dockerEnv, hostWorkDir); err == nil {
		t.Fatalf("work_dir 之外的路径应报错")
	} else if !strings.Contains(err.Error(), "Mounts") {
		t.Fatalf("错误信息应提示增加 Mounts，实际: %v", err)
	}

	// local 环境原样返回（本机路径天然有效，零回归）。
	local := &Environment{Kind: EnvLocal}
	resolvedLocal, err := resolveLoadgenCommand(local, hostWorkDir)
	if err != nil || !strings.HasPrefix(resolvedLocal.Command, "/") {
		t.Fatalf("local 环境应原样返回宿主路径，实际: (%q,%v)", resolvedLocal.Command, err)
	}
}

// TestNormalizeLoadProtocol 校验协议版本归一。
func TestNormalizeLoadProtocol(t *testing.T) {
	if got := normalizeLoadProtocol("  "); got != LoadProtocolV1 {
		t.Fatalf("空协议应回落 %s，实际: %q", LoadProtocolV1, got)
	}
	if got := normalizeLoadProtocol(" rsi.load.v2 "); got != "rsi.load.v2" {
		t.Fatalf("应去空白后原样返回，实际: %q", got)
	}
}

// TestNormalizeProbePath 校验探针路径归一（空 → "/"，无前导斜杠补上）。
func TestNormalizeProbePath(t *testing.T) {
	cases := map[string]string{"": "/", "/": "/", "healthz": "/healthz", " /ready ": "/ready"}
	for in, want := range cases {
		if got := normalizeProbePath(in); got != want {
			t.Fatalf("normalizeProbePath(%q) = %q，期望 %q", in, got, want)
		}
	}
}

// TestLoadSpecCarriesWorkloadFields 钉住 LoadSpec 的字段语义（0 表示「由驱动自决」）。
func TestLoadSpecCarriesWorkloadFields(t *testing.T) {
	spec := LoadSpec{
		DurationSeconds: 8,
		Concurrency:     0,
		RequestRate:     0,
		Target:          LoadTarget{BaseURL: "http://127.0.0.1:1", Host: "127.0.0.1", Port: 1, Mode: LoadTargetModeLocalLoopback},
		WorkDir:         "/tmp/wd",
	}
	if spec.Target.Mode != LoadTargetModeLocalLoopback {
		t.Fatalf("Mode 取值不符合约定: %q", spec.Target.Mode)
	}
	if spec.DurationSeconds != 8 {
		t.Fatalf("窗口时长未带上: %+v", spec)
	}
	if LoadTargetModeDockerNetwork == LoadTargetModeLocalLoopback {
		t.Fatalf("两种 Mode 必须可区分")
	}
	if LoadTargetModeSharedNetns == LoadTargetModeRemote {
		t.Fatalf("两种 Mode 必须可区分")
	}
	if time.Duration(spec.DurationSeconds)*time.Second != 8*time.Second {
		t.Fatalf("DurationSeconds 的单位是秒")
	}
}

// TestClampLoadConcurrency 校验并发度收敛（内置压测器硬编码上限 4096）。
func TestClampLoadConcurrency(t *testing.T) {
	cases := []struct {
		in       int
		want     int
		adjusted bool
	}{
		{in: 0, want: 0, adjusted: false},
		{in: 8, want: 8, adjusted: false},
		{in: MaxLoadConcurrency, want: MaxLoadConcurrency, adjusted: false},
		{in: MaxLoadConcurrency + 1, want: MaxLoadConcurrency, adjusted: true},
		{in: 100000, want: MaxLoadConcurrency, adjusted: true},
		{in: -3, want: 0, adjusted: true},
	}
	for _, tc := range cases {
		got, adjusted := ClampLoadConcurrency(tc.in)
		if got != tc.want || adjusted != tc.adjusted {
			t.Fatalf("ClampLoadConcurrency(%d) = (%d,%v)，期望 (%d,%v)",
				tc.in, got, adjusted, tc.want, tc.adjusted)
		}
	}
	if MaxLoadConcurrency != 4096 {
		t.Fatalf("上限必须与内置压测器一致（4096），实际: %d", MaxLoadConcurrency)
	}
}
