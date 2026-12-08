package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/timeparse"
)

// 本文件是「三个判断环节改走 agent」的桥：分析（ANALYZING）、规划（PLANNING）、
// 候选生成（OPTIMIZING/参数）。
//
// # 为什么这三个环节必须交给 agent，而不是直连模型 API
//
// 直连模型时，模型看到的只有平台拼好的一段摘要（目标 / 基线 / 参数清单）。它看不到源码，
// 看不到运行环境，也不能自己跑一条命令去验证猜测 —— 于是它给出的「瓶颈在哪」「该调什么」
// 本质上是从文字里推断出来的，而不是从事实里看出来的。
//
// 而 RSI 的立身之本是「按证据归因」。证据由谁去取，直接决定结论的可信度：
// 判断者自己取，结论才可能落在事实上。agent 跑在程序工作目录里，能读文件、跑命令、
// 执行程序、采集系统信息 —— **需要什么信息由它判断，平台不限定它能查什么**。
// （这一条是用户明确要求的：平台不能预设「缺什么信息就喂什么」，那仍然是平台在替它想。）
//
// # 为什么保留直连模型路径
//
// agent 是可选组件（未配置、CLI 不可用、超时、不写文件、写坏了……）。任何一次失败都
// 不能让整个任务停下来，因此每条路径都保留原直连实现作为回退，且回退**必须 emit 事件**
// —— 静默回退会让我们永远不知道 agent 到底有没有在干活。

// agentOutDir 是 agent 结构化输出的固定目录（相对程序工作目录）。
//
// 用 .rsi 前缀与平台其它产物保持一致（worktrees / evidence 都在 .rsi 下），
// 且点目录不会被构建工具、包管理器当成源码。
const agentOutDir = ".rsi/agent-out"

// agentStage 描述一个「由 agent 完成、产出 JSON」的环节。
type agentStage struct {
	// Name 是环节标识，同时是输出文件名（analyst / hypothesis / optimizer）。
	Name string
	// Role 是给 agent 的行为说明（复用直连路径的角色描述，保证两条路径的判断口径一致）。
	Role string
	// Shape 是该环节的 JSON 结构（schema 原文，两条路径共用）。
	Shape string
	// Guidance 是附加约束（候选生成环节的「可以只调一部分参数」）。
	Guidance string
	// Context 是平台已知的事实（目标 / 基线 / 参数清单 / 假设 / 历史实验）。
	Context string
}

// outPath 返回本环节输出文件的绝对路径。
func (s agentStage) outPath(workDir string) string {
	return filepath.Join(workDir, agentOutDir, s.Name+".json")
}

// prompt 生成交给 agent 的任务说明。
//
// 写作约束（与「不许预设」直接相关）：
//   - 只交代**能做什么**（读文件 / 跑命令 / 执行程序 / 采集系统信息），绝不列举
//     「该查 CPU 核数、内存、IO」这类具体项 —— 那等于平台替它决定信息需求；
//   - 明确「需要什么信息由你判断」，把取证的主动权交出去；
//   - 输出方式写死为「写文件」，因为 agent 的自然语言输出无法可靠解析成 JSON。
func (s agentStage) prompt(workDir string) string {
	var sb strings.Builder
	sb.WriteString(s.Role + "\n\n")

	sb.WriteString("## 你可以在本地做任何必要的诊断\n")
	sb.WriteString("工作目录：" + workDir + "\n")
	sb.WriteString("这是被测程序的一份完整、可运行的副本。你可以在这个目录里做任何你认为必要的诊断：")
	sb.WriteString("读文件、跑命令、执行程序、采集系统信息。\n")
	sb.WriteString("需要什么信息、看哪些文件、跑哪些命令，由你自己判断 —— 平台不限定你能查什么，")
	sb.WriteString("也不会替你假设「缺什么信息」。\n\n")

	sb.WriteString("## 平台已知的事实\n")
	sb.WriteString(s.Context + "\n\n")

	sb.WriteString("## 交付方式\n")
	sb.WriteString("把结论写成 JSON 写入这个文件（绝对路径）：\n")
	sb.WriteString(s.outPath(workDir) + "\n")
	sb.WriteString("文件内容只放这个 JSON，不要夹带其它文字。JSON 结构：\n")
	sb.WriteString(s.Shape + "\n")
	if strings.TrimSpace(s.Guidance) != "" {
		sb.WriteString("\n" + s.Guidance + "\n")
	}
	sb.WriteString("\n如果你无法完成（例如缺少必要信息、程序跑不起来、命令都失败了），")
	sb.WriteString("把原因写进 JSON 的 `_error` 字段，不要留空文件：\n")
	sb.WriteString(`{"_error":"具体原因，写清你查了什么、为什么还是判断不了"}`)
	sb.WriteString("\n")
	return sb.String()
}

// runAgentJSON 让 agent 完成一个环节，并把结论读回 target。
//
// 返回 error 的每一种成因都要能被人看懂（文件没写 / 写了坏 JSON / agent 自报失败），
// 因为上层会把它原样 emit 到事件流里 —— 那是判断「agent 到底有没有在干活」的唯一线索。
func (r *Runner) runAgentJSON(ctx context.Context, workDir string, stage agentStage, target interface{}) error {
	if r.codingAgent == nil {
		return fmt.Errorf("coding agent 未配置")
	}
	if strings.TrimSpace(workDir) == "" {
		return fmt.Errorf("工作目录为空，无法让 agent 访问程序")
	}
	path := stage.outPath(workDir)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("创建 agent 输出目录失败: %w", err)
	}
	// ★ 先删掉旧文件。不清空的话，agent 这次什么都没写时，我们会读到上一次（甚至上一个
	// 任务）的结论并当成新结果用 —— 这是最坏的一类错误：看起来一切正常，但结论是旧的。
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("清理旧的 agent 输出失败: %w", err)
	}

	summary, err := r.codingAgent.RunTask(ctx, workDir, stage.prompt(workDir))
	if err != nil {
		return fmt.Errorf("agent 执行失败: %w", err)
	}

	data, rerr := os.ReadFile(path)
	if rerr != nil {
		// agent 没写文件：把它自己的输出尾巴带上，便于判断它是「没理解任务」还是「中途放弃」。
		return fmt.Errorf("agent 未产出 %s（期望文件 %s）: %w；agent 输出尾部：%s",
			stage.Name, path, rerr, tailText(summary, 300))
	}

	raw, perr := firstJSONObject(data)
	if perr != nil {
		return fmt.Errorf("agent 输出不是合法 JSON（%s）: %w；文件内容片段：%s", path, perr, tailText(string(data), 300))
	}

	// agent 自报「做不到」时，直接把它的理由带回事件流，而不是让上层看到「解析出空数组」。
	var envelope struct {
		Error string `json:"_error"`
	}
	_ = json.Unmarshal(raw, &envelope)
	if msg := strings.TrimSpace(envelope.Error); msg != "" {
		return fmt.Errorf("agent 报告无法完成：%s", msg)
	}

	if err := json.Unmarshal(raw, target); err != nil {
		return fmt.Errorf("agent 输出的 JSON 与约定结构不符（%s）: %w；内容片段：%s", path, err, tailText(string(raw), 300))
	}
	return nil
}

// firstJSONObject 从可能包着解释文字 / markdown 代码块的输出里取出第一个完整 JSON 对象。
//
// 为什么不直接 json.Unmarshal：agent 经常写 ```json ... ``` 或先写两句说明。要求它「只放
// JSON」是 prompt 里的事，解析层必须容错 —— 解析失败就回退会让一个好结论白白丢掉。
func firstJSONObject(data []byte) ([]byte, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return nil, fmt.Errorf("文件为空")
	}
	start := bytes.IndexByte(trimmed, '{')
	if start < 0 {
		return nil, fmt.Errorf("未找到 JSON 对象起始符")
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed[start:]))
	var raw json.RawMessage
	if err := dec.Decode(&raw); err != nil {
		return nil, err
	}
	return raw, nil
}

// tailText 截取文本尾部（保留最后一段比开头更有用：agent 通常在结尾给出结论或错误）。
func tailText(s string, n int) string {
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return "…" + string(r[len(r)-n:])
}

// workDirForAgent 返回 agent 应该工作在哪（被测程序的工作目录，而不是仓库根）。
//
// 用 ContractWorkDir 而不是 ctx.WorkDir：多目录工程（如 js-demo 的
// BuildSpec.SourceDir=examples/js-demo）里，程序根与仓库根不是一回事；给 agent 一个
// 上层目录会让它连入口文件都找不到。
func workDirForAgent(actx *adapter.Context) string {
	return adapter.ContractWorkDir(actx)
}

// tryAgentStage 尝试让 agent 完成一个环节。
//
// 返回 nil 表示「agent 完成了，且产物通过校验」；否则返回可读原因（调用方据此 emit +
// 回退）。validate 用于拦截「JSON 合法但内容为空」这类语义失败 —— agent 写了个空数组
// 也算交付，但把它当结论用就等于用「没查到瓶颈」冒充「没有瓶颈」。
func (r *Runner) tryAgentStage(ctx context.Context, workDir string, stage agentStage, target interface{}, validate func() error) error {
	if r.codingAgent == nil {
		return errAgentNotConfigured
	}
	if err := r.runAgentJSON(ctx, workDir, stage, target); err != nil {
		return err
	}
	if validate != nil {
		return validate()
	}
	return nil
}

// errAgentNotConfigured 是「部署里没启用 agent」的固定原因。
//
// 单独成一个可判定的值：上层要能区分「没启用」与「启用了但失败」——前者是配置状态，
// 不该在事件里写成故障。
var errAgentNotConfigured = errors.New("未配置 coding agent")

// emitAgentOutcome 用一条事件说明「这个环节走的是 agent 还是回退」。
//
// 必须在每个环节都发：只发完成事件时，回退看起来像「环节没跑」；只发回退事件时，
// 又无法区分「没启用 agent」和「启用了但这次失败」。这一行是判断 agent 有没有真的
// 在干活的唯一线索。
func (r *Runner) emitAgentOutcome(role, nodeStage, subject, stageName string, agentErr error) {
	if agentErr == nil {
		r.emit(role, "status", nodeStage, 0, fmt.Sprintf(
			"%s：由 agent 在本地诊断后产出（%s）", subject, filepath.ToSlash(filepath.Join(agentOutDir, stageName+".json"))))
		return
	}
	if errors.Is(agentErr, errAgentNotConfigured) {
		r.emit(role, "status", nodeStage, 0, fmt.Sprintf(
			"%s：未启用 agent，使用模型直连（配置 coding agent 后本环节会改为本地诊断）", subject))
		return
	}
	r.emit(role, "status", nodeStage, 0, fmt.Sprintf(
		"%s：agent 未产出可用结论，已回退到模型直连（原因：%s）", subject, truncate(agentErr.Error(), 240)))
}

// EnvRunTimeout 是「一次 Run 的总预算」的环境变量名。
const EnvRunTimeout = "RSI_AGENT_RUN_TIMEOUT"

// defaultRunTimeout 是一次 Run 的默认总预算。
//
// # 为什么不再是 5 分钟
//
// 三个判断环节改走 agent 之后，每个环节都是一次完整的本地诊断（读源码、跑命令、必要时
// 跑一次程序），单次就可能几十秒到几分钟；加上源码优化里的改码 + 自测，整轮 5 分钟根本
// 不够。旧值会让任务在 agent 正在干活时被 ctx 取消，表现成「随机失败」，极难归因。
//
// 30 分钟是「够用且不至于让卡死的任务挂太久」的折中；需要更长/更短都可以用环境变量覆盖。
const defaultRunTimeout = 30 * time.Minute

// agentRunTimeout 解析本次 Run 的总预算（未配置/非法时用默认值）。
func agentRunTimeout() time.Duration {
	raw := os.Getenv(EnvRunTimeout)
	if strings.TrimSpace(raw) == "" {
		return defaultRunTimeout
	}
	d, err := timeparse.Parse(raw, defaultRunTimeout)
	if err != nil {
		log.Printf("警告：%s=%q 无法解析（支持 5m / 2h / 1.5d），回退默认 %s: %v",
			EnvRunTimeout, raw, defaultRunTimeout, err)
	}
	if d <= 0 {
		return defaultRunTimeout
	}
	return d
}

// ApplyCandidateConfig 应用一个候选配置：**先恢复成任务原始配置**，再合并候选覆盖。
//
// 独立成函数而不是内联在 Run 的循环里，是为了让「基座必须是原始配置」这条语义
// 有一个可测试的落点（见 config_isolation_test.go 的 TestApplyCandidateConfigStartsFromBaseline）。
// 内联时这行一旦被误删，从任何报告上都看不出来 —— 只会让候选之间的差异悄悄变小。
//
// ApplyCandidateConfig 把候选配置应用到适配器（以基线为起点）。
//
// 为什么导出：`tests/agentwiring` 的配置隔离用例要在包外验证「从基线起算」这条语义。
// 该语义内联后一旦被误删，从任何报告上都看不出来 —— 只会让候选间差异悄悄变小。
func ApplyCandidateConfig(a adapter.Adapter, actx *adapter.Context, baselineConfig, cfg map[string]interface{}) (*adapter.Result, error) {
	adapter.ResetConfiguration(actx, baselineConfig)
	return a.ApplyConfiguration(actx, cfg)
}
