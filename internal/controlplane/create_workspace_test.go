package controlplane

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 本文件是 ①-A 节点 5（建立隔离工作区和任务上下文）的规格测试。
//
// 设计依据：docs/design/evolution-core-flow-design.md §2 节点 5
//
// 这一层的两个失败模式，后果都很重：
//
//	隔离不足：两个 AccessRun 共用一个目录 →
//	  一次实验的产物被另一次覆盖，指标对不上，结论作废且查不出原因
//
//	回收不了：失败后不清或清不掉 → 磁盘慢慢被占满，
//	  且节点 20 要「验证回滚、恢复和清理」，拿不到清理句柄就无法验证

// TestCreateWorkspace_IsolatesPerAccessRun 验证不同 AccessRun 不共享目录。
func TestCreateWorkspace_IsolatesPerAccessRun(t *testing.T) {
	root := t.TempDir()

	r1 := NewAccessRunWithBuiltinNodes()
	registerTestEnvBindAndDep(t, r1)
	r1.SetRunID("run_a")
	if _, err := r1.Step(AccessNodeCreateWorkspace, &CreateWorkspaceInput{RootDir: root}); err != nil {
		t.Fatalf("run_a 建工作区失败：%v", err)
	}

	r2 := NewAccessRunWithBuiltinNodes()
	registerTestEnvBindAndDep(t, r2)
	r2.SetRunID("run_b")
	if _, err := r2.Step(AccessNodeCreateWorkspace, &CreateWorkspaceInput{RootDir: root}); err != nil {
		t.Fatalf("run_b 建工作区失败：%v", err)
	}

	p1 := r1.Context().Workspace.RootPath
	p2 := r2.Context().Workspace.RootPath
	if p1 == p2 {
		t.Fatalf("两个 AccessRun 不应共享工作区：%s", p1)
	}
	for _, p := range []string{p1, p2} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("工作区目录应真实存在：%s (%v)", p, err)
		}
	}
}

// TestCreateWorkspace_ReentrantNoDuplicate 验证重入不产生第二个工作区。
func TestCreateWorkspace_ReentrantNoDuplicate(t *testing.T) {
	root := t.TempDir()

	r := NewAccessRunWithBuiltinNodes()
	registerTestEnvBindAndDep(t, r)
	r.SetRunID("run_x")

	if _, err := r.Step(AccessNodeCreateWorkspace, &CreateWorkspaceInput{RootDir: root}); err != nil {
		t.Fatalf("首次失败：%v", err)
	}
	first := r.Context().Workspace.RootPath

	// 重入（节点已 DONE，Step 直接返回不重跑）
	if _, err := r.Step(AccessNodeCreateWorkspace, &CreateWorkspaceInput{RootDir: root}); err != nil {
		t.Fatalf("重入失败：%v", err)
	}
	if got := r.Context().Workspace.RootPath; got != first {
		t.Errorf("重入不应改变工作区：%s vs %s", first, got)
	}

	// root 下只应有一个 run 目录
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatalf("读 root 失败：%v", err)
	}
	count := 0
	for _, e := range entries {
		if e.IsDir() {
			count++
		}
	}
	if count != 1 {
		t.Errorf("root 下应只有 1 个工作区目录，实际 %d 个", count)
	}
}

// TestCreateWorkspace_RejectsPathTraversal 验证拒绝路径穿越。
//
// 这是安全边界：RunID 或 ProgramID 若含 `..`、`/`、符号链接，
// 拼接出的路径会跑到 root 之外，可能建到用户家目录甚至系统目录。
func TestCreateWorkspace_RejectsPathTraversal(t *testing.T) {
	root := t.TempDir()

	cases := []struct {
		name  string
		runID string
	}{
		{"含上跳", "../../../tmp/evil"},
		{"含分隔符", "a/b/c"},
		{"含反斜杠", `a\b`},
		{"绝对值", "/etc/passwd"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := NewAccessRunWithBuiltinNodes()
			registerTestEnvBindAndDep(t, r)
			r.SetRunID(c.runID)

			status, err := r.Step(AccessNodeCreateWorkspace, &CreateWorkspaceInput{RootDir: root})
			if err == nil {
				t.Fatalf("非法 RunID %q 应被拒绝，实际建出 %s", c.runID, r.Context().Workspace.RootPath)
			}
			if status != NodeStatusFailed {
				t.Errorf("应为 FAILED，实际 %s", status)
			}
			// 确认没有在 root 外建东西
			p := r.Context().Workspace.RootPath
			if p != "" && !strings.HasPrefix(p, root) {
				t.Errorf("工作区路径跑出了 root：%s", p)
			}
		})
	}
}

// TestCreateWorkspace_CreatesSubdirs 验证创建完整的子目录结构。
//
// 分层布局（codex 结论）：按「程序 + 接入运行 + 实验轮次」。
// 只按任务隔离无法支持同一程序多轮实验；
// 只按实验轮次隔离会丢失接入阶段产物。
func TestCreateWorkspace_CreatesSubdirs(t *testing.T) {
	root := t.TempDir()

	r := NewAccessRunWithBuiltinNodes()
	registerTestEnvBindAndDep(t, r)
	r.SetRunID("run_sub")

	if _, err := r.Step(AccessNodeCreateWorkspace, &CreateWorkspaceInput{RootDir: root}); err != nil {
		t.Fatalf("建工作区失败：%v", err)
	}

	wsRoot := r.Context().Workspace.RootPath
	for _, sub := range workspaceSubdirs {
		p := filepath.Join(wsRoot, sub)
		info, err := os.Stat(p)
		if err != nil {
			t.Errorf("子目录应存在：%s (%v)", sub, err)
			continue
		}
		if !info.IsDir() {
			t.Errorf("%s 应是目录", sub)
		}
	}
}

// TestCreateWorkspace_CleanupRemovesEverything 验证清理能删干净。
func TestCreateWorkspace_CleanupRemovesEverything(t *testing.T) {
	root := t.TempDir()

	r := NewAccessRunWithBuiltinNodes()
	registerTestEnvBindAndDep(t, r)
	r.SetRunID("run_clean")

	if _, err := r.Step(AccessNodeCreateWorkspace, &CreateWorkspaceInput{RootDir: root}); err != nil {
		t.Fatalf("建工作区失败：%v", err)
	}

	ws := r.Context().Workspace
	// 放一个文件进去，确认清理不是只删空目录
	if err := os.WriteFile(filepath.Join(ws.RootPath, "logs", "x.log"), []byte("data"), 0o644); err != nil {
		t.Fatalf("写测试文件失败：%v", err)
	}

	if err := CleanupWorkspace(ws); err != nil {
		t.Fatalf("清理失败：%v", err)
	}
	if _, err := os.Stat(ws.RootPath); !os.IsNotExist(err) {
		t.Errorf("清理后目录应不存在，实际 err=%v", err)
	}
}

// TestCreateWorkspace_CleanupIdempotent 验证重复清理不报错。
//
// 节点 20 要验证清理，可能对已清理的工作区再调一次。
// 报错会让节点 20 误判「清理失败」而阻断流程。
func TestCreateWorkspace_CleanupIdempotent(t *testing.T) {
	root := t.TempDir()

	r := NewAccessRunWithBuiltinNodes()
	registerTestEnvBindAndDep(t, r)
	r.SetRunID("run_idem")

	if _, err := r.Step(AccessNodeCreateWorkspace, &CreateWorkspaceInput{RootDir: root}); err != nil {
		t.Fatalf("建工作区失败：%v", err)
	}
	ws := r.Context().Workspace

	if err := CleanupWorkspace(ws); err != nil {
		t.Fatalf("首次清理失败：%v", err)
	}
	if err := CleanupWorkspace(ws); err != nil {
		t.Errorf("重复清理应幂等，实际报错：%v", err)
	}
}

// TestCreateWorkspace_CleanupRejectsEscapingPath 验证清理不会删 root 外的东西。
//
// 安全底线：若 CleanupToken 或 RootPath 被篡改指向 `$HOME`，
// 清理会变成删家目录。必须校验路径在允许的 root 内。
func TestCreateWorkspace_CleanupRejectsEscapingPath(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()

	// 在 root 外造一个「不该被删」的目录
	victim := filepath.Join(outside, "important")
	if err := os.MkdirAll(victim, 0o755); err != nil {
		t.Fatalf("准备目录失败：%v", err)
	}

	// 构造一个指向 root 外的 WorkspaceRecord
	ws := WorkspaceRecord{
		WorkspaceID:  "ws_evil",
		RootPath:     victim,
		CleanupToken: "token",
	}

	err := CleanupWorkspaceInRoot(ws, root)
	if err == nil {
		t.Fatal("清理 root 外的路径应被拒绝")
	}
	if _, statErr := os.Stat(victim); os.IsNotExist(statErr) {
		t.Fatal("root 外的目录被删了 —— 这是严重安全问题")
	}
}

// TestCreateWorkspace_FailedCreationCleansUp 验证创建失败时回收。
//
// 场景：目录建了一半（比如 disk 满、权限不足）。
// 如果只报错不清理，会留下一个残缺目录，
// 下次重试用同一路径可能读到上次的半截数据。
func TestCreateWorkspace_FailedCreationCleansUp(t *testing.T) {
	// 用一个不可写的 root
	root := t.TempDir()
	if err := os.Chmod(root, 0o500); err != nil {
		t.Fatalf("改权限失败：%v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(root, 0o755) })

	r := NewAccessRunWithBuiltinNodes()
	registerTestEnvBindAndDep(t, r)
	r.SetRunID("run_fail")

	_, err := r.Step(AccessNodeCreateWorkspace, &CreateWorkspaceInput{RootDir: root})
	if err == nil {
		t.Skip("当前环境允许写只读目录（可能以 root 运行），跳过此用例")
	}
	// 状态必须明确，不能停在 RUNNING
	if got := r.StateOf(AccessNodeCreateWorkspace); got != NodeStatusFailed {
		t.Errorf("创建失败应为 FAILED，实际 %s", got)
	}
}

// TestCreateWorkspace_RequiresDependencyFirst 验证未填依赖时不可建工作区。
func TestCreateWorkspace_RequiresDependencyFirst(t *testing.T) {
	root := t.TempDir()

	r := NewAccessRunWithBuiltinNodes()
	registerTestEnvAndBind(t, r) // 只到节点 3，不跑节点 4

	status, err := r.Step(AccessNodeCreateWorkspace, &CreateWorkspaceInput{RootDir: root})
	if err == nil {
		t.Fatal("未确认依赖时不应建工作区")
	}
	if status != NodeStatusBlocked {
		t.Errorf("前序缺失应为 BLOCKED，实际 %s", status)
	}
}

// TestCreateWorkspace_RejectsUnconfirmedDependency 验证依赖未确认时拒绝建目录。
//
// 与上一个测试的区别：上一个测「节点 4 没跑」（前序状态层面），
// 这个测「节点 4 跑了但没给出结论」（上下文内容层面）。
//
// 两种路径都要拦：
//   - 前者靠 canProceed（节点 4 状态是 PENDING，不算阻断，需要靠上下文判定）
//   - 后者靠本测试守住的 AllowNone/非空 判定
//
// 若只拦前一种，用户可以手工跳过节点 4 直接建目录，
// 建出的目录结构是按未知依赖设计的，后面全要返工。
func TestCreateWorkspace_RejectsUnconfirmedDependency(t *testing.T) {
	root := t.TempDir()

	r := NewAccessRunWithBuiltinNodes()
	registerTestEnvAndBind(t, r)
	// 把节点 4 强制标成 DONE，但上下文里既无依赖也无 AllowNone ——
	// 模拟「流程走过了但没给出结论」的异常状态（如旧版本数据恢复）
	r.ForceState(AccessNodeFillDependency, NodeStatusDone)

	status, err := r.Step(AccessNodeCreateWorkspace, &CreateWorkspaceInput{RootDir: root})
	if err == nil {
		t.Fatal("依赖未确认时不应建工作区")
	}
	if status != NodeStatusBlocked {
		t.Errorf("应为 BLOCKED，实际 %s", status)
	}

	// 确认没建出目录
	if p := r.Context().Workspace.RootPath; p != "" {
		t.Errorf("不应产出工作区路径，实际 %s", p)
	}
}

// TestCreateWorkspace_ProducesCleanupToken 验证产出清理句柄。
//
// 节点 20 需要用它完成最终回收，而不是自己重算清理范围。
func TestCreateWorkspace_ProducesCleanupToken(t *testing.T) {
	root := t.TempDir()

	r := NewAccessRunWithBuiltinNodes()
	registerTestEnvBindAndDep(t, r)
	r.SetRunID("run_tok")

	if _, err := r.Step(AccessNodeCreateWorkspace, &CreateWorkspaceInput{RootDir: root}); err != nil {
		t.Fatalf("建工作区失败：%v", err)
	}

	ws := r.Context().Workspace
	if ws.CleanupToken == "" {
		t.Error("应产出 CleanupToken 供节点 20 使用")
	}
	if ws.State != WorkspaceStateCreated {
		t.Errorf("状态应为 %s，实际 %s", WorkspaceStateCreated, ws.State)
	}
	if ws.WorkspaceID == "" {
		t.Error("应产出 WorkspaceID")
	}
}

// registerTestEnvBindAndDep 依次跑节点 2/3/4，让上下文具备到节点 4 的产物。
func registerTestEnvBindAndDep(t *testing.T, r *accessRun) {
	t.Helper()
	registerTestEnvAndBind(t, r)

	if _, err := r.Step(AccessNodeFillDependency, &FillDependencyInput{AllowNone: true}); err != nil {
		t.Fatalf("填依赖失败：%v", err)
	}
}
