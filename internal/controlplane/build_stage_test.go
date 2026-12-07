package controlplane

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
)

// 本文件测试 ④-4b：构建与产物登记。
//
// 依据：docs/archive/superseded/phase-4-consensus.md §6.1（④-4b）、§7（失败映射）
//
// 职责边界很窄：**调一次构建，把产物与证据登记下来**。
//
//	不判断候选好坏 —— 那是评价层的事
//	不重试 —— 那是 ④-7 的事
//	不清理 —— 那是 ④-4c/④-7 的事
//
// 但它必须回答三个问题，每个都关系到「数据是否可信」：
//
//	① 构建出来的东西是哪个？  ⇒ 产物 hash（不是「构建成功了」这句空话）
//	② 构建花了多久、输出是什么？⇒ 耗时 + 日志（排障与性能归因都要）
//	③ 构建失败是候选的错还是环境的错？⇒ ⑥ ④-3 已有的失败归类
//
// 为什么产物 hash 必须真算——
//
//	「构建成功」是状态，「产物是什么」才是可复现的前提。
//	只记成功时，两个不同的产物在报告里长得一样，
//	而其中一个可能就是让性能退化的那个。

// ============================================================
// 夹具
// ============================================================

// fakeBuilder 是可编排的构建器。
type fakeBuilder struct {
	mu fakeBuilderState
}

type fakeBuilderState struct {
	called   int
	result   *adapter.Result
	err      error
	// writeFiles 模拟构建产出：相对路径 → 内容
	writeFiles map[string]string
	// workDir 用于真写文件
	workDir string
}

func newFakeBuilder() *fakeBuilder { return &fakeBuilder{} }

func (f *fakeBuilder) Build(_ context.Context, req BuildRequest) (*adapter.Result, error) {
	f.mu.called++
	if f.mu.err != nil {
		return nil, f.mu.err
	}
	// 真写产物文件（让 ArtifactHash 有真实内容可算）
	for rel, content := range f.mu.writeFiles {
		full := filepath.Join(req.OutputDir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(full, []byte(content), 0o755); err != nil {
			return nil, err
		}
	}
	if f.mu.result != nil {
		return f.mu.result, nil
	}
	return &adapter.Result{Status: adapter.StatusSuccess}, nil
}

func (f *fakeBuilder) callCount() int { return f.mu.called }

// buildRequest 造一个完整的构建请求。
func buildRequest(dir string) BuildRequest {
	return BuildRequest{
		ExperimentID:   "e1",
		CandidateID:    "cand-1",
		AdapterID:      "adapter-1",
		AdapterVersion: "1.0.0",
		SnapshotDir:    filepath.Join(dir, "snapshot"),
		OutputDir:      filepath.Join(dir, "build"),
		BuildMode:      adapter.BuildModeSource,
	}
}

// ============================================================
// 1. 产物必须真登记（hash + 大小，不是「成功了」）
// ============================================================

// TestBuildRegistersArtifactHash 验证产物 hash 由真实内容算出。
func TestBuildRegistersArtifactHash(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "snapshot"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	fb := newFakeBuilder()
	fb.mu.writeFiles = map[string]string{"bin/app": "ELF-binary-content"}
	fb.mu.workDir = dir

	out, err := ExecuteBuild(context.Background(), buildRequest(dir), fb)
	if err != nil {
		t.Fatalf("ExecuteBuild: %v", err)
	}
	if len(out.Artifacts) != 1 {
		t.Fatalf("应登记 1 个产物，实际 %d", len(out.Artifacts))
	}
	a := out.Artifacts[0]
	if a.RelPath != "bin/app" {
		t.Fatalf("产物路径不对: %s", a.RelPath)
	}

	// 独立算一遍，确认不是随手填的常量
	sum := sha256.Sum256([]byte("ELF-binary-content"))
	if a.Hash != hex.EncodeToString(sum[:]) {
		t.Fatalf("产物 hash 不是真实内容的 hash: %s", a.Hash)
	}
	if a.Size != int64(len("ELF-binary-content")) {
		t.Fatalf("产物大小不对: %d", a.Size)
	}
	if out.BuildHash == "" {
		t.Fatal("构建 hash 为空")
	}
}

// TestDifferentArtifactsDifferentBuildHash 验证不同产物得到不同 BuildHash。
//
// 只记「构建成功」的实现会让两个不同的产物在报告里长得一样 ——
// 而其中一个可能就是让性能退化的那个。
func TestDifferentArtifactsDifferentBuildHash(t *testing.T) {
	mk := func(content string) string {
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, "snapshot"), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		fb := newFakeBuilder()
		fb.mu.writeFiles = map[string]string{"bin/app": content}
		out, err := ExecuteBuild(context.Background(), buildRequest(dir), fb)
		if err != nil {
			t.Fatalf("ExecuteBuild: %v", err)
		}
		return out.BuildHash
	}
	if mk("v1") == mk("v2") {
		t.Fatal("不同产物得到相同 BuildHash：两个不同产物在报告里会长得一样")
	}
}

// TestBuildHashStableForSameArtifacts 验证同产物多次构建得到同一 hash。
func TestBuildHashStableForSameArtifacts(t *testing.T) {
	mk := func() string {
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, "snapshot"), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		fb := newFakeBuilder()
		fb.mu.writeFiles = map[string]string{"bin/app": "same-content"}
		out, err := ExecuteBuild(context.Background(), buildRequest(dir), fb)
		if err != nil {
			t.Fatalf("ExecuteBuild: %v", err)
		}
		return out.BuildHash
	}
	a, b := mk(), mk()
	if a != b {
		t.Fatalf("同产物两次构建 hash 不同: %s vs %s（缓存永不命中）", a, b)
	}
}

// ============================================================
// 2. 构建模式：NONE / ARTIFACT 不调 Build
// ============================================================

// TestBuildModeNoneSkipsBuild 验证 NONE 模式不调构建器。
//
// 调了会怎样：一个不需要构建的程序（纯运行时参数）可能没有 Build 实现，
// 调用直接报错，于是这个候选被记成「构建失败」——
// 而它本该正常跑。
func TestBuildModeNoneSkipsBuild(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "snapshot"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	req := buildRequest(dir)
	req.BuildMode = adapter.BuildModeNone

	fb := newFakeBuilder()
	out, err := ExecuteBuild(context.Background(), req, fb)
	if err != nil {
		t.Fatalf("ExecuteBuild: %v", err)
	}
	if fb.callCount() != 0 {
		t.Fatalf("NONE 模式调了构建器 %d 次", fb.callCount())
	}
	if !out.Skipped {
		t.Fatal("NONE 模式没标 Skipped")
	}
}

// TestBuildModeArtifactSkipsBuild 验证 ARTIFACT 模式不调构建器。
//
// 与 NONE 的区别：ARTIFACT 有产物（预构建的），只是不需要现场编译。
// 两者都不该调 Build，但 Skipped 的原因不同。
func TestBuildModeArtifactSkipsBuild(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "snapshot"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	req := buildRequest(dir)
	req.BuildMode = adapter.BuildModeArtifact
	// ARTIFACT 模式下制品必须提前存在（预构建产物）
	if err := os.MkdirAll(req.OutputDir, 0o755); err != nil {
		t.Fatalf("mkdir out: %v", err)
	}
	if err := os.WriteFile(filepath.Join(req.OutputDir, "app.bin"), []byte("prebuilt"), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}

	fb := newFakeBuilder()
	out, err := ExecuteBuild(context.Background(), req, fb)
	if err != nil {
		t.Fatalf("ExecuteBuild: %v", err)
	}
	if fb.callCount() != 0 {
		t.Fatalf("ARTIFACT 模式调了构建器 %d 次", fb.callCount())
	}
	if !out.Skipped {
		t.Fatal("ARTIFACT 模式没标 Skipped")
	}
}

// TestBuildModeSourceCallsBuild 是对照组：SOURCE 必须调。
func TestBuildModeSourceCallsBuild(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "snapshot"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	fb := newFakeBuilder()
	if _, err := ExecuteBuild(context.Background(), buildRequest(dir), fb); err != nil {
		t.Fatalf("ExecuteBuild: %v", err)
	}
	if fb.callCount() != 1 {
		t.Fatalf("SOURCE 模式应调构建器 1 次，实际 %d", fb.callCount())
	}
}

// ============================================================
// 3. 构建失败必须归类（候选问题 vs 环境问题）
// ============================================================

// TestCompileErrorIsCandidateProblem 验证确定性编译错误判候选问题。
func TestCompileErrorIsCandidateProblem(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "snapshot"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	fb := newFakeBuilder()
	fb.mu.err = errors.New("build failed: undefined: fooRetry at main.go:42")

	_, err := ExecuteBuild(context.Background(), buildRequest(dir), fb)
	if err == nil {
		t.Fatal("编译错误未报错")
	}
	var be *BuildError
	if !errors.As(err, &be) {
		t.Fatalf("错误类型应为 *BuildError: %v", err)
	}
	if !be.Failure.CandidateProblem {
		t.Fatalf("确定性的编译错误应判候选问题（重试同一个候选只会得到同样的错误）: %+v", be.Failure)
	}
}

// TestDependencyDownloadFailureIsInfraProblem 验证依赖下载失败判环境问题。
//
// 与编译错误相反：仓库连不上不是候选的错，重试可能成功。
func TestDependencyDownloadFailureIsInfraProblem(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "snapshot"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	fb := newFakeBuilder()
	fb.mu.err = errors.New(
		"build failed: cannot download dependency foo-lib: connection refused")

	_, err := ExecuteBuild(context.Background(), buildRequest(dir), fb)
	if err == nil {
		t.Fatal("依赖下载失败未报错")
	}
	var be *BuildError
	if !errors.As(err, &be) {
		t.Fatalf("错误类型应为 *BuildError: %v", err)
	}
	if be.Failure.CandidateProblem {
		t.Fatalf("依赖下载失败被判候选问题（会换掉一个正常的候选）: %+v", be.Failure)
	}
}

// TestBuildTimeoutIsNotCandidateProblem 验证构建超时不算候选问题。
func TestBuildTimeoutIsNotCandidateProblem(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "snapshot"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	fb := newFakeBuilder()
	fb.mu.err = context.DeadlineExceeded

	_, err := ExecuteBuild(context.Background(), buildRequest(dir), fb)
	if err == nil {
		t.Fatal("超时未报错")
	}
	var be *BuildError
	if !errors.As(err, &be) {
		t.Fatalf("错误类型应为 *BuildError: %v", err)
	}
	if be.Failure.CandidateProblem {
		t.Fatal("构建超时被判候选问题")
	}
}

// ============================================================
// 4. 构建失败不得留下半成品产物
// ============================================================

// TestFailedBuildReportsNoArtifacts 验证构建失败时不登记产物。
//
// 登记了会怎样：上层会以为「有产物可用」，而那份产物是构建
// 中途留下的半截文件 —— 它可能能启动，也可能不能，
// 但它的性能数字一定是假的。
func TestFailedBuildReportsNoArtifacts(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "snapshot"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	fb := newFakeBuilder()
	fb.mu.err = errors.New("build failed: syntax error")

	out, err := ExecuteBuild(context.Background(), buildRequest(dir), fb)
	if err == nil {
		t.Fatal("应报错")
	}
	if len(out.Artifacts) != 0 {
		t.Fatalf("构建失败却登记了 %d 个产物（半截文件会被当成可用）", len(out.Artifacts))
	}
	if out.BuildHash != "" {
		t.Fatal("构建失败却给出了 BuildHash")
	}
}

// ============================================================
// 5. 失败必须带日志（排障唯一线索）
// ============================================================

// TestBuildFailureCarriesLog 验证失败时带构建输出。
//
// 不带日志时，运维只看到「构建失败」四个字 ——
// 而真实原因（缺哪个头文件、哪个符号未定义）全丢了。
func TestBuildFailureCarriesLog(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "snapshot"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	fb := newFakeBuilder()
	fb.mu.result = &adapter.Result{
		Status: adapter.StatusFailed,
		Data:   map[string]interface{}{"log": "gcc: error: main.c: No such file or directory"},
	}

	out, err := ExecuteBuild(context.Background(), buildRequest(dir), fb)
	if err == nil {
		t.Fatal("StatusFailed 未报错")
	}
	// 两处都要有：BuildOutput.Log 供上层直接取，BuildError.Log 供
	// 只拿到 error 的调用方（如 ④-7 的重试判定）取。
	// 首次变异（只保留 BuildError.Log）没被检出，因为原测试只断言 out.Log；
	// 现在两处都断言，漏任一处都会红。
	if out.Log == "" {
		t.Fatal("BuildOutput.Log 丢了构建日志（排障唯一线索）")
	}
	if !strings.Contains(out.Log, "gcc: error") {
		t.Fatalf("BuildOutput.Log 内容丢失: %q", out.Log)
	}
	var be *BuildError
	if !errors.As(err, &be) {
		t.Fatalf("错误类型应为 *BuildError: %v", err)
	}
	if be.Log == "" {
		t.Fatal("BuildError.Log 丢了构建日志（只拿到 error 的调用方取不到原因）")
	}
}

// ============================================================
// 6. 产物目录隔离
// ============================================================

// TestBuildWritesIntoOutputDir 验证产物落在指定输出目录。
func TestBuildWritesIntoOutputDir(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "snapshot"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	req := buildRequest(dir)
	fb := newFakeBuilder()
	fb.mu.writeFiles = map[string]string{"bin/app": "x"}

	if _, err := ExecuteBuild(context.Background(), req, fb); err != nil {
		t.Fatalf("ExecuteBuild: %v", err)
	}
	if _, err := os.Stat(filepath.Join(req.OutputDir, "bin/app")); err != nil {
		t.Fatalf("产物没落在 OutputDir 里: %v", err)
	}
}

// TestBuildRejectsEscapingArtifact 验证产物路径逃出输出目录时报错。
//
// 构建器是外部实现，它可能返回任意路径。不校验的话，
// 一次恶意的或写错的构建器能把文件写到任意位置。
func TestBuildRejectsEscapingArtifact(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "snapshot"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	fb := newFakeBuilder()
	// 模拟构建器把文件写到输出目录外
	fb.mu.writeFiles = map[string]string{"../escaped": "pwned"}
	fb.mu.result = &adapter.Result{
		Status: adapter.StatusSuccess,
		Data:   map[string]interface{}{"artifacts": []string{"../escaped"}},
	}

	_, err := ExecuteBuild(context.Background(), buildRequest(dir), fb)
	if err == nil {
		t.Fatal("产物路径逃出输出目录却未报错")
	}
}

// ============================================================
// 7. ARTIFACT 模式必须登记实际制品（codex 评审缺口）
// ============================================================
//
// 初版 `ARTIFACT` 只返回 `Skipped=true`，不登记制品。
// 后续部署节点无法区分「有合法制品」与「仅跳过构建」——
// 前者可部署，后者无物可部署，而两者在日志里长得一样。

// TestArtifactModeRegistersArtifacts 验证 ARTIFACT 模式登记流水线上的制品。
func TestArtifactModeRegistersArtifacts(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "snapshot"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	req := buildRequest(dir)
	req.BuildMode = adapter.BuildModeArtifact
	// 预置制品
	if err := os.MkdirAll(req.OutputDir, 0o755); err != nil {
		t.Fatalf("mkdir out: %v", err)
	}
	if err := os.WriteFile(filepath.Join(req.OutputDir, "app.tar.gz"),
		[]byte("prebuilt"), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}

	fb := newFakeBuilder()
	out, err := ExecuteBuild(context.Background(), req, fb)
	if err != nil {
		t.Fatalf("ExecuteBuild: %v", err)
	}
	if !out.Skipped {
		t.Fatal("ARTIFACT 模式应标 Skipped（不现场编译）")
	}
	if len(out.Artifacts) != 1 {
		t.Fatalf("ARTIFACT 模式未登记制品（部署节点无法区分「有制品」与「仅跳过」）: %d", len(out.Artifacts))
	}
	if out.BuildHash == "" {
		t.Fatal("ARTIFACT 模式缺 BuildHash")
	}
}

// TestArtifactModeWithEmptyOutputFails 验证声明用制品但目录为空时失败。
//
// 静默通过的话，部署节点拿不到任何制品，而错误会出现在
// 「启动失败」—— 根因被推到了下一个阶段。
func TestArtifactModeWithEmptyOutputFails(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "snapshot"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	req := buildRequest(dir)
	req.BuildMode = adapter.BuildModeArtifact

	fb := newFakeBuilder()
	_, err := ExecuteBuild(context.Background(), req, fb)
	if err == nil {
		t.Fatal("ARTIFACT 模式但无制品，未报错（根因会被推到部署阶段）")
	}
}
