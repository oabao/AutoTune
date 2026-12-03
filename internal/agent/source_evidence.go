package agent

import (
	"fmt"
	"strings"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/sourceutil"
	"rsi-platform/internal/optimizer"
)

// 本文件是「源码优化的证据供给」：给编码 agent 递的是**去哪拿证据**，而不是结论。
//
// # 为什么要重写这一层
//
// 历史实现（buildSourceTask）给模型的是这五行：
//
//	优化目标 / 基线指标 / 热点函数 / 目标文件 / 依赖
//
// 再配一句「优先优化热点函数」。它有三个根本问题：
//
//  1. **信息量不足**：热点函数名是「一个名字」，既没有占比也没有行号，更看不出时间
//     到底花在计算上还是等待上。模型拿到名字之后仍然必须靠猜；
//  2. **有方向性**：「优先优化热点函数」是平台的判断，不是模型的判断。当真正的问题
//     不在那个函数里时（例如时间花在线程启动这种不落在任何业务函数上的开销），
//     这句话直接把模型带到错误的地方 —— 而模型本来能自己读源码、跑命令、做实验；
//  3. **写死了具体程序**：`hotspots` 兜底值是某个示例程序里的函数名，对其它语言、
//     其它工程是纯粹的错误信息。
//
// 现在改成：平台把「源码根在哪、诊断文件在哪、怎么复现、基线是多少」交代清楚，
// 由模型自己决定看什么、测什么、改哪里。这条约定必须被测试守住（见 source_evidence_test.go）。

// sourceEvidence 是递给编码 agent 的诊断材料入口。
//
// 全部字段都是**路径与客观事实**，不含任何建议：这里是「证据供给」的唯一收口，
// 想加一条提示词之前先问一遍——它是不是在替模型做判断？
type sourceEvidence struct {
	// SourceRoot 是 agent 可读写的源码根（worktree 副本的绝对路径）。
	SourceRoot string
	// DiagnosticsPath 是平台采集的诊断文件绝对路径（空 = 本程序类型没有采集能力）。
	DiagnosticsPath string
	// DiagnosticsRel 是同上的相对工程根路径（展示用，跨环境可读）。
	DiagnosticsRel string
	// ReproduceCommand 是平台跑负载用的等价命令（不含采集探针）。
	ReproduceCommand string
	// Summary 是一行采集摘要（用于事件流，也是诊断文件的入口提示）。
	Summary string
	// Hotspots 是 profile 命中的函数名（可能为空）。
	//
	// 只用于两处：① 事件文案；② 无编码 agent 时的函数级 Patch 回退路径。
	// **不进 task 文本**：task 指向诊断文件，由模型自己决定关注哪个函数。
	Hotspots []string
	// Source 说明热点来源（profile / heuristic / 空），便于排查「为什么没有热点」。
	Source string
}

// describe 返回用于事件流的一行说明（客观描述采集结果，不含建议）。
func (e *sourceEvidence) describe() string {
	if e == nil {
		return "未采集性能证据"
	}
	parts := make([]string, 0, 3)
	if e.DiagnosticsRel != "" {
		parts = append(parts, "诊断文件 "+e.DiagnosticsRel)
	} else {
		parts = append(parts, "本程序类型未接入自动画像采集")
	}
	if strings.TrimSpace(e.Summary) != "" {
		parts = append(parts, e.Summary)
	}
	if len(e.Hotspots) > 0 {
		parts = append(parts, fmt.Sprintf("profile 命中 %d 个函数", len(e.Hotspots)))
	}
	return strings.Join(parts, "；")
}

// collectSourceEvidence 采集本次源码优化的证据。
//
// 优先走 EvidenceAdapter（能产出诊断文件）；不支持时退回 LocateHotspots
// （只有热点函数名，没有诊断文件）—— 两条路都必须如实反映「有什么、没有什么」，
// 因为下游 task 会据此告诉模型「有没有诊断文件可读」，不能假装有。
//
// 注意这里**只调用一次**采集：EvidenceAdapter 的实现（如 js 适配器）内部已经包含
// 热点定位，再调一次 LocateHotspots 会把两次完整采样跑一遍（几秒钟纯浪费）。
func (r *Runner) collectSourceEvidence(sa adapter.SourceOptimizationAdapter, actx *adapter.Context, root string) *sourceEvidence {
	ev := &sourceEvidence{SourceRoot: root}

	if ea, ok := r.adapter.(adapter.EvidenceAdapter); ok {
		res, err := ea.CollectEvidence(actx)
		if err == nil && res != nil && res.Status == adapter.StatusSuccess {
			ev.DiagnosticsPath, _ = res.Data["diagnostics_path"].(string)
			ev.DiagnosticsRel, _ = res.Data["diagnostics_rel"].(string)
			ev.ReproduceCommand, _ = res.Data["reproduce_command"].(string)
			ev.Summary, _ = res.Data["summary"].(string)
			ev.Hotspots, _ = res.Data["hotspots"].([]string)
			ev.Source = "profile"
			r.emit("analyst", "finding", "ANALYZING", 0, fmt.Sprintf(
				"运行时性能证据已落盘：%s（%s）", orDash(ev.DiagnosticsRel), orDash(ev.Summary)))
			return ev
		}
		// 采集失败不是致命错误：agent 仍能自己测量（它就在 worktree 里，有 shell）。
		reason := "未知原因"
		if err != nil {
			reason = err.Error()
		} else if res != nil && strings.TrimSpace(res.Error) != "" {
			reason = res.Error
		}
		r.emit("analyst", "error", "ANALYZING", 0, fmt.Sprintf(
			"运行时性能证据采集失败（不影响继续优化，agent 需自行测量）：%s", truncate(reason, 300)))
	}

	// 回退：只有热点函数名，没有诊断文件。
	if h, herr := sa.LocateHotspots(actx); herr == nil && h != nil && h.Status == adapter.StatusSuccess {
		ev.Hotspots, _ = h.Data["hotspots"].([]string)
		ev.Source, _ = h.Data["source"].(string)
		if ev.Source == "" {
			ev.Source = "hotspots"
		}
	}
	if len(ev.Hotspots) == 0 {
		r.emit("analyst", "status", "ANALYZING", 0,
			"本次没有定位到任何热点函数：交给 agent 自行诊断（不再用硬编码的函数名兜底）")
	}
	return ev
}

// orDash 把空串渲染成破折号（事件文案里不留空洞）。
func orDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "—"
	}
	return s
}

// buildSourceTask 生成给编码 agent 的任务说明。
//
// ============================ 写作约束（必须遵守） ============================
//
//  1. **只给坐标，不给结论**：说清源码根、诊断文件、复现命令、基线指标，
//     不说「哪里有问题」「该怎么改」；
//  2. **不出现方向性词汇**：任何暗示具体手段的词（池化、复用、批量、预建……）都会把
//     「模型自己发现」变成「模型照着提示做」，价值归零；
//  3. **不内联热点函数名**：诊断文件里已经有完整的占比与行号，内联一个名字只会
//     把模型的注意力锁死在那一个函数上；
//  4. **没有诊断文件时如实说明**，让模型知道必须自己动手测，而不是以为证据缺失
//     等于没有问题。
//
// 这三条由 source_evidence_test.go 里的禁用词与结构断言守住。
func buildSourceTask(goal *optimizer.Goal, baseline map[string]float64, ev *sourceEvidence, model *sourceutil.ProgramModel, file string) string {
	if ev == nil {
		ev = &sourceEvidence{}
	}
	root := ev.SourceRoot
	if strings.TrimSpace(root) == "" {
		root = "（当前目录）"
	}

	var sb strings.Builder
	sb.WriteString("你要改进一个现成程序的性能。请先自己诊断，再动手改代码。\n\n")

	sb.WriteString("## 工作目录\n")
	sb.WriteString(root + "\n")
	sb.WriteString("这是该程序的一份完整可运行副本：可以在这里读文件、跑命令、改代码。所有改动只需落在这个目录内。\n\n")

	sb.WriteString("## 优化目标\n")
	sb.WriteString("- 需要最小化的指标：" + orDash(strings.Join(goal.Minimize, "、")) + "\n")
	sb.WriteString("- 基线指标（平台在本次改动之前测得）：" + orDash(formatMetrics(baseline)) + "\n\n")

	sb.WriteString("## 平台采集到的性能证据\n")
	if strings.TrimSpace(ev.DiagnosticsPath) != "" {
		sb.WriteString("- 诊断文件（绝对路径）：" + ev.DiagnosticsPath + "\n")
		if strings.TrimSpace(ev.DiagnosticsRel) != "" {
			sb.WriteString("  相对工程根的路径：" + ev.DiagnosticsRel + "\n")
		}
		sb.WriteString("- 同目录下还有原始样本：runtime.json（逐次观测记录与时间线）、main-thread.cpuprofile" +
			"（V8 CPU profile，可用 Chrome DevTools 的 Performance 面板打开），字段自解释。\n")
		if strings.TrimSpace(ev.Summary) != "" {
			sb.WriteString("- 采集摘要：" + ev.Summary + "\n")
		}
		sb.WriteString("- 该文件由平台自动生成，你不需要维护它；如果你认为证据不足，可以自己再测。\n\n")
	} else {
		sb.WriteString("- 本程序类型暂未接入自动画像采集，没有现成的诊断文件：需要你自己测量并定位。\n\n")
	}

	sb.WriteString("## 复现一次完整负载\n")
	if strings.TrimSpace(ev.ReproduceCommand) != "" {
		sb.WriteString("```\n" + ev.ReproduceCommand + "\n```\n")
		sb.WriteString("它的 stdout 是一行 JSON，含 correctness / latency_ms 等字段——可以用它判断改动是否破坏正确性、是否真的变快。\n\n")
	} else {
		sb.WriteString("见工程根目录下的构建与运行配置（package.json 的 scripts 或等价入口）。\n\n")
	}

	sb.WriteString("## 目标文件与依赖\n")
	sb.WriteString("- 目标源码文件：" + orDash(file) + "\n")
	if deps := dependencyNames(model); len(deps) > 0 {
		sb.WriteString("- 依赖：" + strings.Join(deps, ", ") + "\n")
	}
	sb.WriteString("\n")

	sb.WriteString("## 交付要求\n")
	sb.WriteString("1. 先说明你从证据里读到了什么：哪些数字与你预期不符、它们对应到哪个文件与行号。\n")
	sb.WriteString("2. 再动手改；只改与结论直接相关的代码，不要顺手重构无关部分。\n")
	sb.WriteString("3. 保持对外行为不变：函数签名、stdout 输出 JSON 的字段与语义、退出码、确定性（checksum 不能变）。\n")
	sb.WriteString("4. 改完必须**自己跑一次项目的测试 / 正确性校验**（不是只看代码）：确认输出 JSON 里的 ")
	sb.WriteString("correctness 仍为 true，并在回答里给出命令与关键输出。")
	sb.WriteString("平台随后会用固定用例独立复验一遍，以平台结果为准。\n")
	sb.WriteString("5. **不要修改任何测试用例文件**（测试、fixture、断言配置都算）。")
	sb.WriteString("平台会在你动手前后比对测试文件的 hash，有任何改动即拒掉这个候选——")
	sb.WriteString("测试是判据的一部分，不属于可以优化的代码。\n")
	sb.WriteString("6. 最后用中文回答：看到什么证据 → 判断问题是什么 → 改了哪里（关键 diff）→ ")
	sb.WriteString("你自己跑的验证命令与结果。\n")

	return sb.String()
}

// dependencyNames 提取依赖名列表（model 为空时返回 nil）。
func dependencyNames(model *sourceutil.ProgramModel) []string {
	if model == nil {
		return nil
	}
	out := make([]string, 0, len(model.Dependencies))
	for _, d := range model.Dependencies {
		if strings.TrimSpace(d.Name) != "" {
			out = append(out, d.Name)
		}
	}
	return out
}
