package controlplane

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// 本文件实现 ①-A 节点 5：建立隔离工作区和任务上下文。
//
// 设计依据：docs/design/evolution-core-flow-design.md §2 节点 5
//
// 两个失败模式，后果都很重：
//
//	隔离不足：两个 AccessRun 共用一个目录 →
//	  一次实验的产物被另一次覆盖，指标对不上，结论作废且查不出原因
//
//	回收不了：失败后不清或清不掉 → 磁盘慢慢占满，
//	  且节点 20 要「验证回滚、恢复和清理」，拿不到清理句柄就无法验证

// WorkspaceStateCreated 表示工作区已创建可用。
const WorkspaceStateCreated = "CREATED"

// WorkspaceStateCleaned 表示已清理完成。
const WorkspaceStateCleaned = "CLEANED"

// WorkspaceStateCleanupFailed 表示清理失败。
//
// 必须与 CLEANED 区分：节点 20 要验证清理结果，
// 分不清「已干净」和「清过但失败了」，回滚验证就是走过场。
const WorkspaceStateCleanupFailed = "CLEANUP_FAILED"

// CodeWorkspaceEscape 表示路径越出工作区根目录。
const CodeWorkspaceEscape = "WORKSPACE_PATH_ESCAPE"

// CodeDependencyNotConfirmed 表示未确认依赖就建工作区。
const CodeDependencyNotConfirmed = "DEPENDENCY_NOT_CONFIRMED"

// workspaceSubdirs 是工作区的固定子目录布局。
//
// 为什么分这些：
//
//	source/       源码检出（回滚要还原到这里）
//	build/        构建产物（构建发现与验证用）
//	runtime/      运行时文件（进程 cwd、临时文件）
//	dependencies/ 依赖缓存（按内容哈希校验，防污染实验）
//	artifacts/    制品（候选包、补丁）
//	logs/         日志（审计与排障）
//	metadata/     元数据（快照、指纹、契约）
//	cleanup/      清理句柄与回收记录（节点 20 用）
//
// 不合并成一个平铺目录：节点 20 回收时需要按类型核对，
// 平铺目录里「哪些是本次产生的」无法判断。
var workspaceSubdirs = []string{
	"source", "build", "runtime", "dependencies",
	"artifacts", "logs", "metadata", "cleanup",
}

// CreateWorkspaceInput 是「建立隔离工作区」节点的输入。
type CreateWorkspaceInput struct {
	// RootDir 是工作区的根目录（所有 AccessRun 共享此父目录）。
	//
	// 由调用方注入而非写死：测试用 t.TempDir()，
	// 生产由配置决定（可能在数据盘、可能按租户分盘）。
	RootDir string `json:"root_dir"`
}

// CreateWorkspaceOutput 是节点 5 的产出。
type CreateWorkspaceOutput struct {
	Workspace WorkspaceRecord `json:"workspace"`
}

// sanitizePathSegment 把一段字符串净化为可安全用于路径的片段。
//
// 安全底线：RunID / ProgramID 可能来自用户输入或外部系统。
// 若含 `..`、`/`、`\`、空字节，拼出的路径会跑到 root 之外，
// 可能建到用户家目录甚至系统目录。
//
// 返回空串表示无法净化（调用方应拒绝）。
func sanitizePathSegment(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	// 明确拒绝危险模式，而不是「净化后使用」：
	// 把 "../../etc" 净化成 "etc" 会让人以为写的是 /root/etc，
	// 实际行为和用户输入无关，这种「静默改变语义」比报错更危险。
	if s == "." || s == ".." ||
		strings.Contains(s, "/") || strings.Contains(s, `\`) ||
		strings.ContainsRune(s, 0) {
		return ""
	}
	// 只保留字母数字、短横线、下划线
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '-', r == '_':
			b.WriteRune(r)
		default:
			// 中文名等非 ASCII 字符替换为下划线：
			// 路径里出现空格/引号/中文在部分文件系统与 shell 脚本中会出问题，
			// 而下划线总是安全的。原始名称保留在元数据里，不丢信息。
			b.WriteRune('_')
		}
	}
	out := strings.Trim(b.String(), "_")
	return out
}

// randomToken 生成随机清理令牌。
//
// 为什么不用时间戳或自增 ID：令牌要作为「有权清理这个目录」的凭据。
// 可预测的令牌等于没有令牌 —— 任何知道命名规则的人都能构造一个去删目录。
func randomToken() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		// crypto/rand 失败在正常系统上是极小概率事件。
		// 返回空串让上层察觉（空令牌必然校验失败，是安全的降级方向）。
		return ""
	}
	return hex.EncodeToString(b)
}

// workspacePath 计算某个 AccessRun 的工作区路径。
//
// 布局：<root>/<runSanitized>/
//
// 为什么按 AccessRun 而非按 Program：
//   - 按 Program：同程序多次接入会互相污染（一次在建目录，另一次在清理）
//   - 按实验轮次：接入阶段还没有实验轮次，产物无处安放
//   - 按 AccessRun：一次接入一个目录，生命周期清晰，回收边界明确
func workspacePath(root, runID, programID string) (string, error) {
	runSeg := sanitizePathSegment(runID)
	if runSeg == "" {
		// runID 为空时用 program 兜底；都空则无法定位
		progSeg := sanitizePathSegment(programID)
		if progSeg == "" {
			return "", fmt.Errorf("RunID 与 ProgramID 均无法作为合法路径片段（含 .. 、分隔符或为空）")
		}
		runSeg = progSeg
	}
	return filepath.Join(root, runSeg), nil
}

// runCreateWorkspaceNode 是节点 5 的执行器。
func runCreateWorkspaceNode(input *AccessNodeInput) (NodeResult, error) {
	if input == nil || input.Payload == nil {
		return NodeResult{
			Status: NodeStatusFailed,
			Code:   "WS_INPUT_MISSING",
			Reason: "建工作区节点缺少输入",
		}, fmt.Errorf("建工作区节点缺少输入")
	}

	in, ok := input.Payload.(*CreateWorkspaceInput)
	if !ok || in == nil {
		return NodeResult{
			Status: NodeStatusFailed,
			Code:   "WS_INPUT_TYPE",
			Reason: "建工作区节点输入类型错误：期望 *CreateWorkspaceInput",
		}, fmt.Errorf("建工作区节点输入类型错误：期望 *CreateWorkspaceInput")
	}

	// 前序约束：依赖已确认。
	//
	// 为什么必须在建目录之前确认依赖：
	// 工作区里要按依赖清单准备挂载、网络配置、缓存目录。
	// 依赖未定时建出来的目录结构是按错误前提设计的，
	// 等用户补完依赖再改，已生效的配置要全部推倒。
	//
	// 判定「已确认」的方式：AllowNone==true（显式声明无依赖）
	// 或 Dependencies 非空。这与节点 4 的语义一致 ——
	// 两者都空说明节点 4 根本没给出结论。
	if input.Context != nil {
		deps := input.Context.Dependencies
		if !deps.AllowNone && len(deps.Dependencies) == 0 {
			return NodeResult{
				Status: NodeStatusBlocked,
				Code:   CodeDependencyNotConfirmed,
				Reason: "外部依赖尚未确认：工作区的挂载与网络配置依赖此信息，确认后再建",
			}, fmt.Errorf("外部依赖尚未确认，不可建工作区")
		}
	} else {
		return NodeResult{
			Status: NodeStatusBlocked,
			Code:   CodeDependencyNotConfirmed,
			Reason: "缺少接入上下文，无法确认依赖状态",
		}, fmt.Errorf("缺少接入上下文")
	}

	if strings.TrimSpace(in.RootDir) == "" {
		return NodeResult{
			Status: NodeStatusFailed,
			Code:   "WS_ROOT_MISSING",
			Reason: "缺少工作区根目录",
		}, fmt.Errorf("缺少工作区根目录")
	}

	rootAbs, err := filepath.Abs(in.RootDir)
	if err != nil {
		return NodeResult{
			Status: NodeStatusFailed,
			Code:   "WS_ROOT_INVALID",
			Reason: fmt.Sprintf("工作区根目录无法解析：%v", err),
		}, err
	}

	wsPath, err := workspacePath(rootAbs, input.RunID, input.Context.ProgramID)
	if err != nil {
		return NodeResult{
			Status: NodeStatusFailed,
			Code:   CodeWorkspaceEscape,
			Reason: fmt.Sprintf("拒绝创建：%v", err),
		}, err
	}

	// 双保险：拼接后再校验一次前缀。
	//
	// 为什么需要两次：sanitizePathSegment 已经拦了 `..`，
	// 但路径拼接经过 filepath.Join 会做 Clean，某些边界情况
	// （如 root 本身是符号链接）可能让结果跑出预期范围。
	// 这一层是廉价的最终防线。
	if !strings.HasPrefix(wsPath+string(filepath.Separator), rootAbs+string(filepath.Separator)) {
		return NodeResult{
			Status: NodeStatusFailed,
			Code:   CodeWorkspaceEscape,
			Reason: fmt.Sprintf("工作区路径 %s 越出根目录 %s", wsPath, rootAbs),
		}, fmt.Errorf("工作区路径越出根目录")
	}

	// 创建目录。任何一步失败都要回收已建内容。
	//
	// 只报错不清理会留下残缺目录：下次重试若复用同一路径，
	// 可能读到上次的半截数据（比如 metadata 里挂着上次的指纹）。
	cleanupOnFail := func() {
		_ = os.RemoveAll(wsPath)
	}

	if err := os.MkdirAll(wsPath, 0o750); err != nil {
		cleanupOnFail()
		return NodeResult{
			Status: NodeStatusFailed,
			Code:   "WS_CREATE_FAILED",
			Reason: fmt.Sprintf("创建工作区目录失败：%v", err),
		}, err
	}

	for _, sub := range workspaceSubdirs {
		if err := os.MkdirAll(filepath.Join(wsPath, sub), 0o750); err != nil {
			cleanupOnFail()
			return NodeResult{
				Status: NodeStatusFailed,
				Code:   "WS_SUBDIR_FAILED",
				Reason: fmt.Sprintf("创建子目录 %s 失败：%v", sub, err),
			}, err
		}
	}

	wsID := "ws_" + randomToken()[:12]
	token := randomToken()
	if token == "" {
		cleanupOnFail()
		return NodeResult{
			Status: NodeStatusFailed,
			Code:   "WS_TOKEN_FAILED",
			Reason: "生成清理令牌失败（随机源不可用）",
		}, fmt.Errorf("生成清理令牌失败")
	}

	ws := WorkspaceRecord{
		WorkspaceID:  wsID,
		RootPath:     wsPath,
		ProgramID:    input.Context.ProgramID,
		AccessRunID:  input.RunID,
		State:        WorkspaceStateCreated,
		CleanupToken: token,
	}

	return NodeResult{
		Status: NodeStatusDone,
		Output: CreateWorkspaceOutput{Workspace: ws},
	}, nil
}

// CleanupWorkspace 清理工作区。
//
// 直接按记录里的 RootPath 删，不做 root 校验 —— 这是给「已信任的
// 内部记录」用的便捷入口。外部来源（从库里读回、跨进程恢复）
// 必须用 CleanupWorkspaceInRoot 带 root 校验。
func CleanupWorkspace(ws WorkspaceRecord) error {
	if strings.TrimSpace(ws.RootPath) == "" {
		return fmt.Errorf("工作区路径为空，拒绝清理")
	}
	return removeWorkspaceDir(ws.RootPath)
}

// CleanupWorkspaceInRoot 在指定 root 内清理工作区。
//
// 供节点 20（验证回滚、恢复和清理）与恢复路径使用：
// 从库里读回的 WorkspaceRecord 可能被篡改或损坏，
// 若直接按 RootPath 删，一个错误的路径就是一次数据灾难。
func CleanupWorkspaceInRoot(ws WorkspaceRecord, root string) error {
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return fmt.Errorf("根目录无法解析：%w", err)
	}
	pathAbs, err := filepath.Abs(ws.RootPath)
	if err != nil {
		return fmt.Errorf("工作区路径无法解析：%w", err)
	}
	if !strings.HasPrefix(pathAbs+string(filepath.Separator), rootAbs+string(filepath.Separator)) {
		return fmt.Errorf("拒绝清理：%s 不在根目录 %s 之内", pathAbs, rootAbs)
	}
	return removeWorkspaceDir(pathAbs)
}

// removeWorkspaceDir 删除目录，幂等。
//
// 幂等很重要：节点 20 可能对已清理的工作区再调用一次，
// 报错会让它误判「清理失败」而阻断整个流程。
func removeWorkspaceDir(path string) error {
	if err := os.RemoveAll(path); err != nil {
		return err
	}
	// RemoveAll 对不存在的路径返回 nil，天然幂等。
	// 再确认一次：若目录还在说明没删掉（权限/被占用），必须报错。
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("目录仍存在，清理未生效：%s", path)
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("检查清理结果失败：%w", err)
	}
	return nil
}
