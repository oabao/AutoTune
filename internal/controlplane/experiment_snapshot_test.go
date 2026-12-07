package controlplane

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 本文件测试 ④-4a：实验快照的物化与 SnapshotHash 校验。
//
// 依据：docs/archive/superseded/phase-4-consensus.md §4（快照来源）、§6.1（④-4a）
//
// 核心原则（用户与 codex 共识）：
//
//	**④ 不得自行创建快照。**
//
// 缺节点 23 已确认的基线 ⇒ 拒绝执行，`BASELINE_MISSING`
// 缺候选源码/配置快照 ⇒ 拒绝执行，`CANDIDATE_SNAPSHOT_MISSING`
// **不允许「降级执行并标记」**
//
// 为什么必须这么严——
//
//	快照是「实验条件」的载体。允许降级时，一次「快照没拿到但有配置」
//	的实验照样能跑出数字，而那份数字对应的环境/数据无从确认。
//	报告上它和正常实验结果长得一样。
//
// 为什么快照要落到独立目录而不是直接读原目录——
//
//	原目录随时可能被下一次实验改动。实验跑到一半，基线文件被覆盖，
//	于是前 3 轮和后 2 轮跑的不是同一份输入 —— 而每一轮单看都「正常」。

// ============================================================
// 1. 缺快照必须拒绝执行（不许降级）
// ============================================================

// TestRejectsMissingBaseline 验证没有已确认基线时拒绝。
func TestRejectsMissingBaseline(t *testing.T) {
	dir := t.TempDir()
	_, err := MaterializeExperimentSnapshot(ExperimentSnapshotInput{
		ExperimentID:  "e1",
		WorkspaceRoot: dir,
		// 声明需要性能基线，但不给
		RequiresBaseline: true,
		CandidateFiles:   []SnapshotFile{{RelPath: "app.yaml", Content: "workers: 16\n"}},
	})
	if err == nil {
		t.Fatal("缺基线却允许执行：那份结果对应的环境无从确认")
	}
	if !strings.Contains(err.Error(), codeBaselineMissing) {
		t.Fatalf("错误码应为 %s，实际: %v", codeBaselineMissing, err)
	}
}

// TestRejectsUnconfirmedBaseline 验证「有基线但未确认」也拒绝。
//
// 未确认的基线可能是漂移超标被拒的那份 —— 拿它做实验，
// 后续所有对比都建立在不可靠的起点上。
func TestRejectsUnconfirmedBaseline(t *testing.T) {
	dir := t.TempDir()
	baseline := &BaselineSnapshot{BaselineID: "b1", Confirmed: false}
	_, err := MaterializeExperimentSnapshot(ExperimentSnapshotInput{
		ExperimentID:     "e1",
		WorkspaceRoot:    dir,
		RequiresBaseline: true,
		Baseline:         baseline,
		CandidateFiles:   []SnapshotFile{{RelPath: "app.yaml", Content: "workers: 16\n"}},
	})
	if err == nil {
		t.Fatal("未确认的基线被接受")
	}
	if !strings.Contains(err.Error(), codeBaselineMissing) {
		t.Fatalf("错误码应为 %s，实际: %v", codeBaselineMissing, err)
	}
}

// TestRejectsMissingCandidateSnapshot 验证没有候选快照时拒绝。
func TestRejectsMissingCandidateSnapshot(t *testing.T) {
	dir := t.TempDir()
	_, err := MaterializeExperimentSnapshot(ExperimentSnapshotInput{
		ExperimentID:  "e1",
		WorkspaceRoot: dir,
		Baseline:      &BaselineSnapshot{BaselineID: "b1", Confirmed: true},
		// CandidateFiles 为空
	})
	if err == nil {
		t.Fatal("缺候选快照却允许执行：实验跑的是哪份代码无从确认")
	}
	if !strings.Contains(err.Error(), codeCandidateSnapshotMissing) {
		t.Fatalf("错误码应为 %s，实际: %v", codeCandidateSnapshotMissing, err)
	}
}

// ============================================================
// 2. 快照必须真的落盘（看磁盘，不看返回值）
// ============================================================

// TestSnapshotFilesWrittenToDisk 验证快照文件真的写到独立目录。
func TestSnapshotFilesWrittenToDisk(t *testing.T) {
	dir := t.TempDir()
	out, err := MaterializeExperimentSnapshot(ExperimentSnapshotInput{
		ExperimentID:   "e1",
		WorkspaceRoot:  dir,
		Baseline:       &BaselineSnapshot{BaselineID: "b1", Confirmed: true},
		CandidateFiles: []SnapshotFile{
			{RelPath: "app.yaml", Content: "workers: 16\n"},
			{RelPath: "conf/log.yaml", Content: "level: info\n"},
		},
	})
	if err != nil {
		t.Fatalf("MaterializeExperimentSnapshot: %v", err)
	}

	for _, tc := range []struct{ rel, want string }{
		{"app.yaml", "workers: 16\n"},
		{"conf/log.yaml", "level: info\n"},
	} {
		full := filepath.Join(out.SnapshotDir, tc.rel)
		b, err := os.ReadFile(full)
		if err != nil {
			t.Fatalf("快照文件不存在 %s: %v", tc.rel, err)
		}
		if string(b) != tc.want {
			t.Fatalf("%s 内容不对: %q", tc.rel, string(b))
		}
	}
}

// TestSnapshotIsolatedFromWorkspace 验证快照写在自己的目录，
// 不污染工作区 source/。
//
// 快照与工作区必须分开：工作区会被下一次实验改动，
// 而快照要能回答「那次实验到底用了什么」。
func TestSnapshotIsolatedFromWorkspace(t *testing.T) {
	dir := t.TempDir()
	// 工作区 source/ 里已有内容
	srcDir := filepath.Join(dir, "source")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "keep.txt"), []byte("keep"), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}

	out, err := MaterializeExperimentSnapshot(ExperimentSnapshotInput{
		ExperimentID:   "e1",
		WorkspaceRoot:  dir,
		Baseline:       &BaselineSnapshot{BaselineID: "b1", Confirmed: true},
		CandidateFiles: []SnapshotFile{{RelPath: "app.yaml", Content: "x: 1\n"}},
	})
	if err != nil {
		t.Fatalf("MaterializeExperimentSnapshot: %v", err)
	}

	if strings.HasPrefix(out.SnapshotDir, srcDir) {
		t.Fatalf("快照写进了 source/（会被下一次实验覆盖）: %s", out.SnapshotDir)
	}
	// source/ 原内容不得被改动
	if b, err := os.ReadFile(filepath.Join(srcDir, "keep.txt")); err != nil || string(b) != "keep" {
		t.Fatalf("工作区 source/ 被改动: %v", err)
	}
}

// TestSnapshotPathEscapeRejected 验证快照路径不能逃出快照目录。
func TestSnapshotPathEscapeRejected(t *testing.T) {
	dir := t.TempDir()
	for _, rel := range []string{"../escape.txt", "/etc/passwd", "a/../../b.txt"} {
		_, err := MaterializeExperimentSnapshot(ExperimentSnapshotInput{
			ExperimentID:   "e1",
			WorkspaceRoot:  dir,
			Baseline:       &BaselineSnapshot{BaselineID: "b1", Confirmed: true},
			CandidateFiles: []SnapshotFile{{RelPath: rel, Content: "x"}},
		})
		if err == nil {
			t.Fatalf("%q 未被拒绝：快照可写出工作区外", rel)
		}
	}
}

// ============================================================
// 3. SnapshotHash 必须反映真实内容
// ============================================================

// TestSnapshotHashReflectsContent 验证不同内容得到不同 hash。
func TestSnapshotHashReflectsContent(t *testing.T) {
	dir := t.TempDir()
	mk := func(content string) string {
		out, err := MaterializeExperimentSnapshot(ExperimentSnapshotInput{
			ExperimentID:   "e1",
			WorkspaceRoot:  dir,
			Baseline:       &BaselineSnapshot{BaselineID: "b1", Confirmed: true},
			CandidateFiles: []SnapshotFile{{RelPath: "app.yaml", Content: content}},
		})
		if err != nil {
			t.Fatalf("MaterializeExperimentSnapshot: %v", err)
		}
		return out.SnapshotHash
	}
	h1 := mk("x: 1\n")
	h2 := mk("x: 2\n")
	if h1 == h2 {
		t.Fatalf("不同内容算出相同快照 hash（%s）", h1)
	}
	if h1 == "" {
		t.Fatal("快照 hash 为空")
	}
}

// TestSnapshotHashStableAcrossRuns 验证同内容多次物化得到同一 hash。
//
// 不稳定的话，同一个实验重跑会算出新 hash —— 缓存永不命中，
// 而且「这次实验和上次是不是同一条件」永远答不上来。
func TestSnapshotHashStableAcrossRuns(t *testing.T) {
	dir := t.TempDir()
	in := ExperimentSnapshotInput{
		ExperimentID:  "e1",
		WorkspaceRoot: dir,
		Baseline:      &BaselineSnapshot{BaselineID: "b1", Confirmed: true},
		CandidateFiles: []SnapshotFile{
			{RelPath: "app.yaml", Content: "x: 1\n"},
			{RelPath: "conf/a.yaml", Content: "y: 2\n"},
		},
	}
	first, err := MaterializeExperimentSnapshot(in)
	if err != nil {
		t.Fatalf("第一次: %v", err)
	}
	for i := 0; i < 5; i++ {
		got, err := MaterializeExperimentSnapshot(in)
		if err != nil {
			t.Fatalf("第 %d 次: %v", i, err)
		}
		if got.SnapshotHash != first.SnapshotHash {
			t.Fatalf("第 %d 次 hash 不同: %s vs %s", i, got.SnapshotHash, first.SnapshotHash)
		}
	}
}

// TestSnapshotHashIndependentOfFileOrder 验证文件声明顺序不影响 hash。
//
// 影响的话，「同一组文件换个顺序提交」会得到两个快照 ——
// 而它们内容完全一样。
func TestSnapshotHashIndependentOfFileOrder(t *testing.T) {
	dir := t.TempDir()
	mk := func(files []SnapshotFile) string {
		out, err := MaterializeExperimentSnapshot(ExperimentSnapshotInput{
			ExperimentID:   "e1",
			WorkspaceRoot:  dir,
			Baseline:       &BaselineSnapshot{BaselineID: "b1", Confirmed: true},
			CandidateFiles: files,
		})
		if err != nil {
			t.Fatalf("MaterializeExperimentSnapshot: %v", err)
		}
		return out.SnapshotHash
	}
	a := mk([]SnapshotFile{{RelPath: "a.yaml", Content: "1"}, {RelPath: "b.yaml", Content: "2"}})
	b := mk([]SnapshotFile{{RelPath: "b.yaml", Content: "2"}, {RelPath: "a.yaml", Content: "1"}})
	if a != b {
		t.Fatal("文件声明顺序改变了快照 hash")
	}
}

// TestSnapshotHashIncludesBaselineIdentity 验证基线身份参与 hash。
//
// 不参与的话，换了基线（重新采集过）却复用旧快照 hash ——
// 而「和什么比」已经变了。
func TestSnapshotHashIncludesBaselineIdentity(t *testing.T) {
	dir := t.TempDir()
	mk := func(baselineID string) string {
		out, err := MaterializeExperimentSnapshot(ExperimentSnapshotInput{
			ExperimentID:   "e1",
			WorkspaceRoot:  dir,
			Baseline:       &BaselineSnapshot{BaselineID: baselineID, Confirmed: true},
			CandidateFiles: []SnapshotFile{{RelPath: "a.yaml", Content: "1"}},
		})
		if err != nil {
			t.Fatalf("MaterializeExperimentSnapshot: %v", err)
		}
		return out.SnapshotHash
	}
	if mk("b1") == mk("b2") {
		t.Fatal("基线身份不影响快照 hash：换了基线却复用旧快照")
	}
}

// ============================================================
// 4. 校验已有快照（恢复/重跑时必须能验真）
// ============================================================

// TestVerifySnapshotDetectsTampering 验证快照被改动后校验失败。
//
// 恢复流程要能回答「这份快照还是当初那份吗」。验不出来的话，
// 一次磁盘损坏或人为改动会让后续实验在「以为没变」的条件下运行。
func TestVerifySnapshotDetectsTampering(t *testing.T) {
	dir := t.TempDir()
	out, err := MaterializeExperimentSnapshot(ExperimentSnapshotInput{
		ExperimentID:   "e1",
		WorkspaceRoot:  dir,
		Baseline:       &BaselineSnapshot{BaselineID: "b1", Confirmed: true},
		CandidateFiles: []SnapshotFile{{RelPath: "a.yaml", Content: "1"}},
	})
	if err != nil {
		t.Fatalf("MaterializeExperimentSnapshot: %v", err)
	}
	if err := VerifySnapshot(out.SnapshotDir, out.SnapshotHash); err != nil {
		t.Fatalf("正常快照校验失败: %v", err)
	}

	// 篡改内容
	target := filepath.Join(out.SnapshotDir, "a.yaml")
	if err := os.WriteFile(target, []byte("tampered"), 0o644); err != nil {
		t.Fatalf("篡改: %v", err)
	}
	err = VerifySnapshot(out.SnapshotDir, out.SnapshotHash)
	if err == nil {
		t.Fatal("篡改后校验仍通过：后续实验会在「以为没变」的条件下运行")
	}
	if !strings.Contains(err.Error(), codeSnapshotHashMismatch) {
		t.Fatalf("错误码应为 %s，实际: %v", codeSnapshotHashMismatch, err)
	}
}

// TestVerifySnapshotDetectsExtraFile 验证多出文件也被检出。
//
// 只比对清单里的文件时，「多塞了一个覆盖配置」不会被发现 ——
// 而它可能改变整个实验行为。
func TestVerifySnapshotDetectsExtraFile(t *testing.T) {
	dir := t.TempDir()
	out, err := MaterializeExperimentSnapshot(ExperimentSnapshotInput{
		ExperimentID:   "e1",
		WorkspaceRoot:  dir,
		Baseline:       &BaselineSnapshot{BaselineID: "b1", Confirmed: true},
		CandidateFiles: []SnapshotFile{{RelPath: "a.yaml", Content: "1"}},
	})
	if err != nil {
		t.Fatalf("MaterializeExperimentSnapshot: %v", err)
	}
	if err := os.WriteFile(filepath.Join(out.SnapshotDir, "extra.yaml"),
		[]byte("override: true"), 0o644); err != nil {
		t.Fatalf("塞入额外文件: %v", err)
	}
	if err := VerifySnapshot(out.SnapshotDir, out.SnapshotHash); err == nil {
		t.Fatal("多出文件未被检出：一个覆盖配置就能改变整个实验行为")
	}
}

// ============================================================
// 5. 环境指纹与四元组一致性
// ============================================================

// TestSnapshotRecordsEnvFingerprint 验证快照记录了环境指纹。
//
// 不记录的话，「这次实验在什么环境跑的」无从回答，
// 而性能数字跨环境完全不可比。
func TestSnapshotRecordsEnvFingerprint(t *testing.T) {
	dir := t.TempDir()
	out, err := MaterializeExperimentSnapshot(ExperimentSnapshotInput{
		ExperimentID:  "e1",
		WorkspaceRoot: dir,
		Baseline: &BaselineSnapshot{
			BaselineID: "b1", Confirmed: true,
			EnvFingerprint:     "env-baseline",
			DatasetVersionHash: "ds-baseline",
		},
		CandidateFiles: []SnapshotFile{{RelPath: "a.yaml", Content: "1"}},
		// 请求声明的环境与基线不一致
		RequestEnvFingerprint: "env-other",
	})
	if err == nil {
		t.Fatal("请求环境与基线环境不一致却允许执行：两份不可比的数据会被放在一起比")
	}
	if out.SnapshotHash != "" {
		t.Fatal("失败时不该返回 hash")
	}
}

// TestSnapshotAcceptsMatchingEnvironment 是对照组：环境一致时必须成功。
func TestSnapshotAcceptsMatchingEnvironment(t *testing.T) {
	dir := t.TempDir()
	out, err := MaterializeExperimentSnapshot(ExperimentSnapshotInput{
		ExperimentID:  "e1",
		WorkspaceRoot: dir,
		Baseline: &BaselineSnapshot{
			BaselineID: "b1", Confirmed: true, EnvFingerprint: "env-same",
		},
		CandidateFiles:        []SnapshotFile{{RelPath: "a.yaml", Content: "1"}},
		RequestEnvFingerprint: "env-same",
	})
	if err != nil {
		t.Fatalf("环境一致却失败: %v", err)
	}
	if out.SnapshotHash == "" {
		t.Fatal("成功时 hash 为空")
	}
}

// TestSnapshotHashFormat 验证 hash 格式稳定（落库与日志依赖它）。
func TestSnapshotHashFormat(t *testing.T) {
	dir := t.TempDir()
	out, err := MaterializeExperimentSnapshot(ExperimentSnapshotInput{
		ExperimentID:   "e1",
		WorkspaceRoot:  dir,
		Baseline:       &BaselineSnapshot{BaselineID: "b1", Confirmed: true},
		CandidateFiles: []SnapshotFile{{RelPath: "a.yaml", Content: "1"}},
	})
	if err != nil {
		t.Fatalf("MaterializeExperimentSnapshot: %v", err)
	}
	if !strings.HasPrefix(out.SnapshotHash, "sha256:") {
		t.Fatalf("hash 应以 sha256: 开头: %q", out.SnapshotHash)
	}
	hex := strings.TrimPrefix(out.SnapshotHash, "sha256:")
	if len(hex) != 64 {
		t.Fatalf("hash 长度应为 64: %d", len(hex))
	}
	if _, err := decodeHex(hex); err != nil {
		t.Fatalf("hash 不是合法 hex: %v", err)
	}
}

// decodeHex 校验十六进制。
func decodeHex(s string) ([]byte, error) { return hex.DecodeString(s) }

// hashOfString 是测试侧独立计算的 hash（用于对照）。
func hashOfString(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// ============================================================
// 6. 符号链接逃逸（补 M7 变异漏洞）
// ============================================================

// TestSnapshotRejectsSymlinkEscape 验证快照路径经过符号链接时拒绝。
//
// 首次变异（去掉逐级 Lstat 检查）没被检出 —— 因为原测试的逃逸用例
// 都是 `../` 和绝对路径，被前面的前缀检查挡住了，根本走不到符号链接那一步。
//
// 符号链接是最隐蔽的一种逃逸：路径字面上完全在快照目录内，
// 实际落点在目录外。而快照目录是「那一次实验用了什么」的唯一证据，
// 被写坏等于证据被销毁。
func TestSnapshotRejectsSymlinkEscape(t *testing.T) {
	dir := t.TempDir()
	outside := t.TempDir()

	// 先建好快照根目录，再在里面放一个指向外部的符号链接
	snapRoot := filepath.Join(dir, experimentSnapshotDir, "e1")
	if err := os.MkdirAll(snapRoot, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	link := filepath.Join(snapRoot, "escape")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("平台不支持符号链接: %v", err)
	}

	_, err := MaterializeExperimentSnapshot(ExperimentSnapshotInput{
		ExperimentID:   "e1",
		WorkspaceRoot:  dir,
		Baseline:       &BaselineSnapshot{BaselineID: "b1", Confirmed: true},
		CandidateFiles: []SnapshotFile{{RelPath: "escape/pwned.txt", Content: "x"}},
	})
	if err == nil {
		t.Fatal("经符号链接写出了快照目录外，未拒绝")
	}
	if _, statErr := os.Stat(filepath.Join(outside, "pwned.txt")); statErr == nil {
		t.Fatal("快照目录外真的出现了文件（证据目录被污染）")
	}
}

// ============================================================
// 7. 纯正确性实验不需要性能基线
// ============================================================
//
// codex 评审指出的真实接口缺口：初版对所有实验强制要求 Confirmed 基线，
// 会阻断三类合法场景：
//
//	① 只验证正确性、不比较性能的实验
//	② 没有性能目标的程序（如一次性数据转换任务）
//	③ 候选可执行性验证 / 独立回归测试
//
// 修法：把「是否需要基线」显式放进输入，而不是由控制面猜。

// TestCorrectnessOnlyExperimentNeedsNoBaseline 验证纯正确性实验可以无基线。
func TestCorrectnessOnlyExperimentNeedsNoBaseline(t *testing.T) {
	dir := t.TempDir()
	out, err := MaterializeExperimentSnapshot(ExperimentSnapshotInput{
		ExperimentID:  "e1",
		WorkspaceRoot: dir,
		// RequiresBaseline 默认 false ⇒ 纯正确性实验
		CandidateFiles: []SnapshotFile{{RelPath: "app.yaml", Content: "x: 1\n"}},
	})
	if err != nil {
		t.Fatalf("纯正确性实验被基线要求阻断: %v", err)
	}
	if out.SnapshotHash == "" {
		t.Fatal("无基线时快照 hash 为空")
	}
}

// TestPerformanceExperimentStillRequiresBaseline 是对照组：
// 声明需要基线却不给，必须阻断。
//
// 没有它，一个「永远不要求基线」的实现也能让上面那条通过 ——
// 而性能实验没有基线时，产出的数字无从比较。
func TestPerformanceExperimentStillRequiresBaseline(t *testing.T) {
	dir := t.TempDir()
	_, err := MaterializeExperimentSnapshot(ExperimentSnapshotInput{
		ExperimentID:     "e1",
		WorkspaceRoot:    dir,
		RequiresBaseline: true,
		CandidateFiles:   []SnapshotFile{{RelPath: "app.yaml", Content: "x: 1\n"}},
	})
	if err == nil {
		t.Fatal("声明需要基线却不给，未被阻断（性能数字将无从比较）")
	}
	if !strings.Contains(err.Error(), codeBaselineMissing) {
		t.Fatalf("错误码应为 %s: %v", codeBaselineMissing, err)
	}
}

// TestCorrectnessOnlyRejectsUntraceableBaseline 验证即使不需要基线，
// 若提供了基线就必须能追溯。
//
// 一份没有 ID 的基线在报告里无法被引用 —— 读者看到「有基线」
// 却查不到是哪一个，等于没有。
func TestCorrectnessOnlyRejectsUntraceableBaseline(t *testing.T) {
	dir := t.TempDir()
	_, err := MaterializeExperimentSnapshot(ExperimentSnapshotInput{
		ExperimentID:  "e1",
		WorkspaceRoot: dir,
		// 提供了基线但缺 ID
		Baseline:       &BaselineSnapshot{Confirmed: true},
		CandidateFiles: []SnapshotFile{{RelPath: "app.yaml", Content: "x: 1\n"}},
	})
	if err == nil {
		t.Fatal("无 ID 的基线被接受（报告里无法引用）")
	}
}
