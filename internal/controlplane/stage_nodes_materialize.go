package controlplane

import (
	"context"

	"rsi-platform/internal/experiment"
)

// 本文件实现「物化 / 快照 / 构建（节点 5 / 2 / 6）」的节点逻辑（④-6 从 stage_handler.go 抽出）。
//
// 拆分原因：原文件 557 行、13 个 case，codex 报告 05 指出
// 「handler switch 从 13 case 涨到 16 case，**必须在 ④-6 拆**」。
//
// 拆法保持简单：**switch 留在 stage_handler.go 作为索引**（一眼看到
// 全部节点），但每个 case 的实现搬到这里成独立函数。这样：
//
//	· 读一个节点的逻辑不必跨过三百行无关代码
//	· 新增节点时只需在 switch 加一行 + 在本文件加一个函数
//	· 分组只看得出「哪几个节点属同一阶段」，不影响编译期约束
//
// 刻意不引入「节点注册表 + init()」那种动态机制：
// 它会让「某个节点由谁处理」在运行期才能确定，
// 而静态 switch 在编译期就能发现「漏了/重了」。

// nodeCreateSnapshot 处理节点 experiment.NodeCreateSnapshot。
func nodeCreateSnapshot(
	carried *StageOutput, deps StageDeps, gctx context.Context,
	reg CleanupRegistrar, cleanupCtx func() (context.Context, context.CancelFunc),
) (experiment.Artifact, experiment.NodeStatus, string, string) {
			out, err := MaterializeExperimentSnapshot(deps.Snapshot.Input)
			if err != nil {
				return carried, experiment.NodeFailed, "SNAPSHOT_FAILED", err.Error()
			}
			carried.Snapshot = &out
			return carried, experiment.NodePassed, "", ""
}

// nodeMaterializeCandidate 处理节点 experiment.NodeMaterializeCandidate。
func nodeMaterializeCandidate(
	carried *StageOutput, deps StageDeps, gctx context.Context,
	reg CleanupRegistrar, cleanupCtx func() (context.Context, context.CancelFunc),
) (experiment.Artifact, experiment.NodeStatus, string, string) {
			// 节点 5 复用 ③-2 的物化器（已合入），不重新实现。
			//
			// 不启动物化时如实 SKIPPED：有些候选只改运行时参数，
			// 不碰源码文件。判 PASSED 会让报告显示「已物化 1 个候选」，
			// 而实际一个文件都没写。
			if !deps.Materialize.Enabled {
				return carried, experiment.NodeSkipped, "", "本次候选无源码变更，跳过物化"
			}
			out, err := MaterializeCandidate(deps.Materialize.Input)
			if err != nil {
				return carried, experiment.NodeFailed, "MATERIALIZE_FAILED", err.Error()
			}
			_ = out
			return carried, experiment.NodePassed, "", ""
}

// nodeBuildOrFetchArtifact 处理节点 experiment.NodeBuildOrFetchArtifact。
func nodeBuildOrFetchArtifact(
	carried *StageOutput, deps StageDeps, gctx context.Context,
	reg CleanupRegistrar, cleanupCtx func() (context.Context, context.CancelFunc),
) (experiment.Artifact, experiment.NodeStatus, string, string) {
			if deps.Build.Builder == nil {
				return carried, experiment.NodeBlocked, "BUILDER_MISSING",
					"未配置构建器"
			}
			out, err := ExecuteBuild(gctx, deps.Build.Request, deps.Build.Builder)
			carried.Build = &out
			if err != nil {
				return carried, experiment.NodeFailed, codeOfBuildErr(err), err.Error()
			}
			return carried, experiment.NodePassed, "", ""
}

