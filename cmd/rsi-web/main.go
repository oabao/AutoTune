// rsi-web：RSI 平台 Web 工作台服务（ControlPlane §13 API + §6 工作台 + §14.3 实时更新）。
//
// 提供：
//   - 静态托管 React 前端（web/dist，SPA fallback）。
//   - 程序 / 发现 / 优化任务 / 候选 / 报告 REST API。
//   - 任务 Agent 事件流 SSE 推送。
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/bootstrap"
	"rsi-platform/internal/adapter/remote"
	"rsi-platform/internal/artifact"
	"rsi-platform/internal/auth"
	"rsi-platform/internal/codeindex"
	"rsi-platform/internal/codingagent"
	"rsi-platform/internal/controlplane"
	"rsi-platform/internal/gateway"
	"rsi-platform/internal/global"
	"rsi-platform/internal/knowledge"
	"rsi-platform/internal/llm"
	"rsi-platform/internal/meta"
	"rsi-platform/internal/rbac"
	"rsi-platform/internal/replay"
	"rsi-platform/internal/secret"
	"rsi-platform/internal/store"
	"rsi-platform/internal/worker"
)

// demoBuildTimeout 是启动时构建 go-demo 的超时上限（防止编译卡死拖住 web 启动）。
const demoBuildTimeout = 120 * time.Second

// buildDemo 构建 go-demo 二进制到临时目录。
func buildDemo() (string, error) {
	dir, err := os.MkdirTemp("", "rsi-demo-")
	if err != nil {
		return "", err
	}
	bin := filepath.Join(dir, "go-demo")
	cctx, cancel := context.WithTimeout(context.Background(), demoBuildTimeout)
	defer cancel()
	cmd := exec.CommandContext(cctx, goBin(), "build", "-o", bin, "rsi-platform/examples/go-demo")
	cmd.Env = append(os.Environ(),
		"CGO_ENABLED=0",
		"GOTOOLCHAIN=local",
		"GOPROXY=https://goproxy.cn,direct",
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		if cctx.Err() == context.DeadlineExceeded {
			return "", fmt.Errorf("构建 go-demo 超时（%s）", demoBuildTimeout)
		}
		return "", fmt.Errorf("构建 go-demo 失败: %v\n%s", err, out)
	}
	return bin, nil
}

// goBin 定位 Go 工具链（优先环境变量，其次本地 toolchain，最后系统 go）。
func goBin() string {
	if p := os.Getenv("RSI_GO_BIN"); p != "" {
		return p
	}
	if home := os.Getenv("HOME"); home != "" {
		cand := filepath.Join(home, "rsi-toolchain/go/bin/go")
		if _, err := os.Stat(cand); err == nil {
			return cand
		}
	}
	return "go"
}

// projectRoot 定位项目根目录（含 go.mod），用于 Adapter 的源码发现。
func projectRoot() string {
	cctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if out, err := exec.CommandContext(cctx, goBin(), "env", "GOMOD").Output(); err == nil {
		mod := strings.TrimSpace(string(out))
		if mod != "" && mod != os.DevNull && mod != "NUL" {
			return filepath.Dir(mod)
		}
	}
	if wd, err := os.Getwd(); err == nil {
		return wd
	}
	return "."
}

// sseWrite 写一条 SSE 数据帧。
func sseWrite(w io.Writer, v interface{}) {
	b, _ := json.Marshal(v)
	_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
}

// serveTaskEventBacklog 为「不在内存运行态」的任务回放落库事件，然后正常结束响应。
//
// 用途：SSE 路由在 runner.Subscribe 失败时的一条 200 兜底通道。
// 之所以不直接 404：任务是否存在于数据库与它是否正在本进程运行是两件事，
// 对历史任务订阅 SSE 本来就应该「拿到完整历史后自然结束」，而不是报错。
//
// 返回值：true = 已写出 200 响应（调用方不要再写）；false = 任务确实不存在（调用方返回 404）。
func serveTaskEventBacklog(c *gin.Context, repo *store.Repository, taskID string) bool {
	if repo == nil {
		return false
	}
	rows, err := repo.ListTaskEvents(taskID)
	if err != nil {
		log.Printf("警告：任务 %s 事件回放读取失败: %v", taskID, err)
		return false
	}
	if len(rows) == 0 {
		// 无事件时仍需区分「任务存在但尚无事件」与「任务不存在」。
		if _, taskErr := repo.GetTask(taskID); taskErr != nil {
			return false
		}
	}

	c.Writer.Header().Set("Content-Type", "text/event-stream")
	c.Writer.Header().Set("Cache-Control", "no-cache")
	c.Writer.Header().Set("Connection", "keep-alive")
	c.Writer.Header().Set("X-Accel-Buffering", "no")
	c.Status(http.StatusOK)
	for _, row := range rows {
		sseWrite(c.Writer, row)
	}
	c.Writer.Flush()
	return true
}

// initData 初始化数据库与模型网关（DEC-009 + 任务落库）。
//
// 返回 repo（用于任务/产物落库，DB 不可用时为 nil）、gw（模型路由，DB 不可用时回退内存态）、mgw（管理接口，DB 不可用时为 nil）。
func initData() (*store.Repository, llm.Resolver, *gateway.Gateway) {
	// 连接串可用 RSI_DB_DSN 覆盖（默认走开发库）。用途：
	//   - 验证/CI 时指向独立库，避免污染开发库里的模型配置与任务数据；
	//   - 生产按部署环境注入，不再依赖代码里的常量。
	dsn := strings.TrimSpace(os.Getenv("RSI_DB_DSN"))
	if dsn == "" {
		dsn = store.DefaultDSN
	}
	db, err := store.Open(dsn)
	if err != nil {
		log.Printf("PostgreSQL 不可用，仅内存态: %v", err)
		return nil, envGateway(), nil
	}
	if err := store.Migrate(db); err != nil {
		log.Printf("数据库迁移失败，仅内存态: %v", err)
		return nil, envGateway(), nil
	}
	repo := store.NewRepository(db)

	key := secret.KeyFromEnv()
	if key == nil {
		log.Printf("警告：未设置 RSI_SECRET_KEY，模型 auth_token 将明文存储")
	}
	g := gateway.New(repo, key)
	if err := g.Refresh(); err != nil {
		log.Printf("模型配置加载失败，回退环境变量: %v", err)
		return repo, envGateway(), nil
	}
	if !g.Enabled() {
		cfg, ok := llm.ConfigFromEnv()
		if !ok {
			log.Printf("数据库无模型配置且未设置 LLM 环境变量，使用规则化搜索兜底")
			return repo, g, g
		}
		if err := g.SeedDefault(cfg); err != nil {
			log.Printf("模型配置 seed 失败: %v", err)
			return repo, envGateway(), nil
		}
		log.Printf("已从环境变量 seed 模型配置到数据库（model=%s base=%s）", cfg.Model, cfg.BaseURL)
	}
	return repo, g, g
}

// envGateway 用环境变量构造内存态网关（仅 default 角色）。
func envGateway() llm.Resolver {
	if cfg, ok := llm.ConfigFromEnv(); ok {
		return llm.NewGateway(map[string]llm.Config{llm.RoleDefault: cfg})
	}
	return nil
}

// isValidRole 校验角色槽是否合法（default + 各 Agent 角色）。
func isValidRole(role string) bool {
	if role == llm.RoleDefault {
		return true
	}
	for _, r := range llm.Roles {
		if r == role {
			return true
		}
	}
	return false
}

// tokenTTL 读取 RSI_TOKEN_TTL（Go duration 字符串），默认 24h。
func tokenTTL() time.Duration {
	ttl := auth.DefaultTTL
	if v := os.Getenv("RSI_TOKEN_TTL"); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			ttl = d
		} else {
			log.Printf("警告：RSI_TOKEN_TTL 非法（%s），使用默认 %s", v, ttl)
		}
	}
	return ttl
}

// setAdapterStatus 统一处理 Adapter 启停：落库 + 改内存 → 失效 Resolve 缓存 → 审计。
//
// 错误映射：不存在 → 404；DB 不可用 → 503；非法状态 → 400。
func setAdapterStatus(c *gin.Context, adapterSvc *controlplane.AdapterService, reg *controlplane.Registry, adminSvc *controlplane.AdminService, id string, status adapter.AdapterStatus, action string) {
	if err := adapterSvc.SetStatus(id, status); err != nil {
		switch {
		case errors.Is(err, adapter.ErrAdapterNotFound):
			c.JSON(http.StatusNotFound, gin.H{"error": "未知 Adapter: " + id})
		case errors.Is(err, controlplane.ErrDBUnavailable):
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "数据库不可用"})
		default:
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		}
		return
	}
	reg.InvalidateResolutions()
	if adminSvc != nil {
		_ = adminSvc.Audit("system", action, id, "OK", "")
	}
	c.JSON(http.StatusOK, gin.H{"adapter_id": id, "status": string(status)})
}

// orphanServeReapTimeout 是启动时全量回收 serve 容器的超时上限。
//
// 比任务结束钩子（30s）宽：启动时才需要「全量扫一遍」，容器数量可能较多，且此时
// 没有任何用户请求在等，慢一点无妨；但必须有上界，避免 daemon 卡死时 goroutine 永久泄漏。
const orphanServeReapTimeout = 60 * time.Second

// reapOrphanServeContainers 清一次历史孤儿 serve 容器（进程启动钩子，L3 兜底）。
//
// 只做「枚举 + 判定 + 删除」，判定逻辑在 adapter.shouldReapServe（owner pid 存活的不动）。
// 非 docker 环境（ContainerRuntimeFor 返回 ErrNoContainerRuntime / ErrRemoteUnsupported）
// 静默跳过：这是正常路径，不该刷日志。
func reapOrphanServeContainers() {
	rt, err := adapter.ContainerRuntimeFor(adapter.EnvDocker)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), orphanServeReapTimeout)
	defer cancel()
	names, rerr := rt.ReapServe(ctx, adapter.ReapOptions{})
	if rerr != nil {
		log.Printf("清理历史 serve 容器失败（不影响启动）: %v", rerr)
		return
	}
	if len(names) > 0 {
		log.Printf("已清理 %d 个历史 serve 容器: %v", len(names), names)
	}
}

// evalNetworkReapTTL 是孤儿压测网络的回收 TTL。
//
// 与 serve 容器同一策略（24h）：网络本身极轻量（几乎没有资源占用），而误杀的代价很高
// （正在跑的任务会立刻失去 serve 与压测客户端之间的连通性，采到的窗口全部作废），
// 因此宁可多留一天，也不冒误杀的风险。
const evalNetworkReapTTL = 24 * time.Hour

// reapOrphanEvalNetworks 清一次历史孤儿压测网络（进程启动钩子，L3 兜底）。
//
// 为什么需要它：网络是任务级资源，正常路径由任务收口处（controlplane 的 defer）删除，
// 但进程被 kill -9 / 异常退出时那条 defer 来不及跑，网络就会累积。
// 判定在 adapter.ReapEvalNetworks：**前缀 + 无容器连接 + 超 TTL 三条同时满足**才删，
// 宁可漏收也不误杀活跃任务的网络。
// 非 docker 环境（ContainerRuntimeFor 返回错误）静默跳过：这是正常路径，不该刷日志。
func reapOrphanEvalNetworks() {
	if _, err := adapter.ContainerRuntimeFor(adapter.EnvDocker); err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), orphanServeReapTimeout)
	defer cancel()
	names, err := adapter.ReapEvalNetworks(ctx, evalNetworkReapTTL)
	if err != nil {
		log.Printf("清理历史压测网络失败（不影响启动）: %v", err)
		return
	}
	if len(names) > 0 {
		log.Printf("已清理 %d 个孤儿压测网络: %v", len(names), names)
	}
}

func main() {
	demoBin, err := buildDemo()
	if err != nil {
		log.Fatalf("构建示例程序失败: %v", err)
	}
	log.Printf("go-demo 二进制: %s", demoBin)

	areg := bootstrap.Builtins()

	// 进程启动时清一次历史孤儿 serve 容器（上次进程被 kill -9 / 重启后遗留的）。
	//
	// 为什么必须异步：docker CLI 往返可能数百毫秒（daemon 冷启动时更久），不能阻塞 web 启动。
	// 为什么必须有：serve 容器的清理只有三条路径（ctx watcher / Stop / ReapServe），而
	// 进程被强杀时前两条都来不及跑 —— 没有这一步，遗留容器会一直占着宿主端口与内存。
	// 判定交给 adapter.shouldReapServe：owner pid 存活的不动（可能属于另一个还活着的实例），
	// pid 已死的立即删。失败只告警，不阻断启动（清理是尽力而为）。
	go reapOrphanServeContainers()
	// 同理清一次孤儿压测网络：任务结束时 controlplane 会删网络，但强杀进程时那次 defer
	// 跑不到，没有这一步网络会一直累积（`docker network ls` 里越堆越多）。
	go reapOrphanEvalNetworks()

	// 出厂程序声明（领域型）由 Composition Root 汇总后注入：Core 不认识任何具体产品，
	// 但 /api/v1/programs 的条目与注入顺序必须与 P1b 之前逐字一致。
	reg := controlplane.NewRegistryWithAdapters(projectRoot(), demoBin, areg, bootstrap.Programs()...)
	repo, gw, mgw := initData()
	if gw == nil || !gw.Enabled() {
		log.Printf("未配置任何模型，使用规则化搜索兜底")
	}

	// 登录 token 签名器（复用 RSI_SECRET_KEY，域分离派生；production 缺 key 会启动 Fatal）。
	signer := auth.SignerFromEnv(tokenTTL())

	// 幂等 seed demo 管理员（org_demo + admin + organization_admin）。
	if repo != nil {
		if err := controlplane.SeedDemoAdmin(repo); err != nil {
			log.Printf("demo 管理员 seed 失败: %v", err)
		}
	}

	var persister *controlplane.Persister
	if repo != nil {
		persister = controlplane.NewPersister(repo)
	}

	// 回载已持久化的构建/测试/验证契约（含多检查项正确性契约，D06 §4.6）。
	if persister != nil {
		for _, p := range reg.Programs() {
			if spec, err := persister.LoadBuildSpec(p.ID); err == nil && spec != nil {
				reg.SetBuildSpec(p.ID, spec)
			}
		}
	}

	// 程序注册表同步：内置程序按代码幂等落库（不覆盖用户配置），用户注册的程序从 DB 回载。
	// 失败仅告警（DB 不可用时降级为纯内置程序，不影响启动）。
	if err := controlplane.SyncPrograms(reg, repo); err != nil {
		log.Printf("程序注册表同步失败（降级为内置程序）: %v", err)
	}
	log.Printf("shell 命令默认超时: %s（环境变量 RSI_BUILD_TIMEOUT）", adapter.DescribeShellTimeout())

	// P1：Adapter 插件化注册中心（统一数据源 = 内存 manifest + 内存 status）。
	// 启动时 upsert 元数据快照 + seed capability + 用 DB status 覆盖内存态；
	// repo 为 nil（DB 不可用）时降级为纯内存态，GET 仍可返回。
	adapterSvc := controlplane.NewAdapterService(areg, repo)
	if err := adapterSvc.SyncFromRegistry(); err != nil {
		log.Printf("适配器注册元数据同步失败: %v", err)
	}

	strategies := meta.NewRegistry()
	runner := controlplane.NewRunner(reg, gw, persister, strategies)

	// 检查点存储（断点续跑）：每轮结束把迭代状态落库，进程重启后可从上一轮继续。
	// 未接线数据库时保持 nil —— 执行器行为与未引入检查点前完全一致（不落库、不恢复）。
	if repo != nil {
		runner.SetCheckpointStore(controlplane.NewCheckpointStore(repo))
	}

	// 启动恢复：执行器在进程内，重启后遗留的「运行中」任务不可能自愈，
	// 统一标记为 INTERRUPTED（并写中断原因），避免前端永久显示「运行中」。
	// 失败仅告警、不阻断启动；用户可对中断任务手动重跑。
	if err := runner.Recover(context.Background()); err != nil {
		log.Printf("中断任务恢复失败（不影响启动）: %v", err)
	}

	// 本地 coding agent（源码优化「编码」环节委托 claude CLI 自主改码）。
	// 复用 optimizer_source 角色的模型配置（DeepSeek 后端，token 已解密）。
	if gw != nil {
		if cl := gw.ClientFor(llm.RoleOptimizerSource); cl != nil {
			if ca := codingagent.NewFromConfig(cl.Config()); ca != nil {
				runner.SetCodingAgent(ca)
				log.Printf("已启用本地 coding agent（claude CLI）执行源码优化编码")
			}
		}
	}

	knowledgeSvc := controlplane.NewKnowledgeService(repo)
	runner.SetKnowledgeService(knowledgeSvc)

	artifactManager := artifact.NewManager(".rsi/artifacts", repo)
	runner.SetArtifactManager(artifactManager)

	// 影子评估回放：任务完成后采集可回放工件（Recorder 为 nil 时在线主链路 no-op）。
	replayRecorder := replay.NewRecorder(artifactManager)
	runner.SetRecorder(replayRecorder)

	workerManager := worker.NewManager(time.Minute, repo)

	// 分布式分发通道：在 worker.Manager（调度权威）之上叠加 Job 队列 + 租约连通 + 结果回写。
	dispatcher := worker.NewDispatcher(workerManager)

	// 周期故障检测 + 过期 lease 重排（w 掉线后由其在线 worker 接管，设计 §4.2）。
	go func() {
		t := time.NewTicker(10 * time.Second)
		defer t.Stop()
		for range t.C {
			_ = workerManager.DetectFailures()
			_ = dispatcher.RequeueExpiredJobs()
		}
	}()

	// 启动重建：在注册 local-worker 之前，从 DB 恢复三包内存态（worker 先标记 OFFLINE 再加载）。
	// 重建失败仅告警并降级内存态，不阻断启动。
	hydrateRuntime(knowledgeSvc, artifactManager, workerManager)

	_ = workerManager.Register(&worker.Worker{
		ID:            "local-worker",
		WorkerVersion: worker.CurrentWorkerVersion,
		Status:        worker.StatusReady,
		Resources:     worker.Resources{CPUTotal: 4, CPUAvailable: 4, MemoryTotalMB: 8192, MemoryAvailableMB: 8192},
		Capabilities:  worker.ExecutorCapabilities("go", "cpp", "java"),
		Labels:        map[string]string{"host": "local"},
	})
	_ = workerManager.Heartbeat("local-worker")
	// 持续心跳，避免 local-worker 因 leaseTTL 超时被判离线（D04 §5.3）。
	go func() {
		t := time.NewTicker(20 * time.Second)
		defer t.Stop()
		for range t.C {
			_ = workerManager.Heartbeat("local-worker")
		}
	}()

	// 优化任务实验执行经 Worker 调度（领取/租约/归还/故障检测，D04 §16.3）。
	runner.SetWorkerScheduler(workerManager, "local-worker")
	// 候选评价接入分布式分发通道（有在线远端 worker 走远程，否则进程内回退）。
	runner.SetDispatcher(dispatcher)

	// 影子回放执行器（P0 规则化回放进程内同步执行，独立 worker 池预置、P1 LLM 回放才真正消费）。
	replayWorkerManager := worker.NewManager(time.Minute)
	_ = replayWorkerManager.Register(&worker.Worker{
		ID:            "replay-worker",
		WorkerVersion: worker.CurrentWorkerVersion,
		Status:        worker.StatusReady,
		Resources:     worker.Resources{CPUTotal: 1, CPUAvailable: 1, MemoryTotalMB: 512, MemoryAvailableMB: 512},
		Capabilities:  worker.ExecutorCapabilities("go", "cpp", "java"),
		Labels:        map[string]string{"host": "local", "role": "replay"},
	})
	replayExecutor := replay.NewReplayExecutor(replay.ExecutorOpts{
		Worker:   replayWorkerManager,
		WorkerID: "replay-worker",
		// 回放的降级/回落说明：既要进服务日志（运维排查用），也会随
		// controlplane.MetaIterationResult.ReplayNotices 上到界面 —— 回放没有任务级
		// 事件流（它跑在 Meta 迭代里，不挂在某个用户任务上），日志是这份信息的
		// 运维出口，迭代结果是用户出口，两者都不能少：只有日志 = 用户在界面上
		// 看不到「这次回放其实降级了」。
		Emit: func(taskID, message string) {
			log.Printf("[回放] task=%s %s", taskID, message)
		},
	})
	shadowEvaluator := replay.NewShadowEvaluator()

	// 计算配额：从注册程序构造资源拓扑，为每个程序分配预算（D11 §8.3 Greedy）。
	topo := global.NewTopology()
	topo.AddNode(&global.Node{ID: "local-node", CPUCores: 16, MemoryGB: 32, CPUAllocatable: 12, MemoryAllocatable: 24})
	quotaBudgets := map[string]global.ResourceBudget{}
	for _, p := range reg.Programs() {
		topo.AddProgram(&global.Program{ID: p.ID, NodeID: "local-node", Priority: global.P2})
		quotaBudgets[p.ID] = global.ResourceBudget{
			CPU:      global.Range{Min: 1, Target: 4, Max: 8},
			MemoryGB: global.Range{Min: 2, Target: 8, Max: 16},
		}
	}
	quotaAllocations := []global.Allocation{}
	if allocs, err := global.Allocate(topo, quotaBudgets); err == nil {
		quotaAllocations = allocs
	} else {
		log.Printf("计算配额分配失败: %v", err)
	}

	var metaSvc *controlplane.MetaService
	if persister != nil {
		metaSvc = controlplane.NewMetaService(persister, gw, strategies, reg,
			replayRecorder, replayExecutor, shadowEvaluator)
	}

	// Meta 自动进化调度器：定期自己跑、自己晋级（默认关闭，RSI_META_ENABLED=true 开启）。
	// 未启用时不启动后台 goroutine，行为与「纯人工触发」完全一致。
	var metaScheduler *controlplane.MetaScheduler
	if metaSvc != nil {
		metaCfg := controlplane.MetaSchedulerConfigFromEnv()
		metaScheduler = controlplane.NewMetaScheduler(metaSvc, metaCfg)
		if metaCfg.Enabled {
			metaScheduler.Start(context.Background())
			log.Printf("Meta 自动进化已启用，间隔 %s，最少历史 %d", metaCfg.Interval, metaCfg.MinHistory)
		} else {
			log.Printf("Meta 自动进化未启用（设置 RSI_META_ENABLED=true 开启）")
		}
	}

	var adminSvc *controlplane.AdminService
	if repo != nil {
		adminSvc = controlplane.NewAdminService(repo)
	}

	// P2：外部插件加载机制（remote 唯一接线点，composition root）。
	// 启动时从 DB ReloadPersisted 重建外部插件实例并恢复状态。
	remoteMgr := remote.NewManager(remote.ManagerConfig{
		ArtifactsDir: ".rsi/plugins",
		Runtime: adapter.RuntimeInfo{
			OS:           runtime.GOOS,
			Architecture: runtime.GOARCH,
			SDKVersion:   adapter.CurrentSDKVersion,
		},
		Audit: func(action, resource, result, detail string) {
			if adminSvc != nil {
				_ = adminSvc.Audit("system", action, resource, result, detail)
			}
		},
	}, repo)
	if err := remoteMgr.ReloadPersisted(areg); err != nil {
		log.Printf("外部插件恢复失败: %v", err)
	}

	r := gin.Default()

	// ---- 前端静态资源（web/dist，SPA fallback）----
	distDir := "./web/dist"
	distAssets := filepath.Join(distDir, "assets")
	distIndex := filepath.Join(distDir, "index.html")
	if _, err := os.Stat(distIndex); err == nil {
		r.Static("/assets", distAssets)
		r.GET("/", func(c *gin.Context) {
			c.File(distIndex)
		})
		r.NoRoute(func(c *gin.Context) {
			if strings.HasPrefix(c.Request.URL.Path, "/api") {
				c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
				return
			}
			c.File(distIndex)
		})
	} else {
		log.Printf("提示：未找到 %s，请先在 web/ 下执行 npm run build（或使用 Vite dev server）。", distIndex)
	}

	public := r.Group("/api/v1")

	// ①-A 接入流程的 24 节点计划（只读，不含状态，无需认证）。
	//
	// 为什么放公开组：
	//   - 内容是静态元数据（节点名、分组、是否可选），不含任何用户数据
	//   - 前端在登录页之前就要能展示「接入需要哪几步」
	//   - 编排骨架若不接任何出口就是死代码（Go 链接器会裁掉）
	public.GET("/access/plan", func(c *gin.Context) {
		c.JSON(http.StatusOK, controlplane.BuildAccessPlanResponse())
	})

	// ①-B 程序进化控制入口的 6 个控制节点计划（只读）。
	//
	// 与 /access/plan 同理：控制节点定义若不接出口就是死代码，
	// Go 链接器会把它整段裁掉 —— 那样「实现了 ①-B」只是自我感觉良好，
	// 线上二进制里根本没有这段逻辑。
	public.GET("/evolution/plan", func(c *gin.Context) {
		c.JSON(http.StatusOK, controlplane.BuildEvolutionPlanResponse())
	})

	// ①-B 的五级预算层级（只读）。
	//
	// 与上面同理：层级账本若不接出口就是死代码，
	// Go 链接器会把整段实现裁掉。
	public.GET("/evolution/budget-plan", func(c *gin.Context) {
		c.JSON(http.StatusOK, controlplane.BuildEvolutionBudgetPlan())
	})

	// ①-B ↔ ② 的组级协议（只读）。
	public.GET("/evolution/group-protocol", func(c *gin.Context) {
		c.JSON(http.StatusOK, controlplane.BuildGroupDecisionProtocol())
	})

	// ①-B 的事件裁决优先级与终止原因映射（只读）。
	public.GET("/evolution/event-plan", func(c *gin.Context) {
		c.JSON(http.StatusOK, controlplane.BuildEvolutionEventPlan())
	})

	// ①-B 的暂停/恢复约束（只读）。
	public.GET("/evolution/lifecycle-plan", func(c *gin.Context) {
		c.JSON(http.StatusOK, controlplane.BuildEvolutionLifecyclePlan())
	})

	// ①-B 的重启恢复规则（只读）。
	public.GET("/evolution/recovery-plan", func(c *gin.Context) {
		c.JSON(http.StatusOK, controlplane.BuildEvolutionRecoveryPlan())
	})

	// ①-B 的事件持久化与审计规则（只读）。
	public.GET("/evolution/audit-plan", func(c *gin.Context) {
		c.JSON(http.StatusOK, controlplane.BuildEvolutionEventAuditPlan())
	})

	// ② 策略/假设层的组协议与五类证据概念（只读）。
	public.GET("/hypothesis/protocol-plan", func(c *gin.Context) {
		c.JSON(http.StatusOK, controlplane.BuildHypothesisProtocolPlan())
	})

	// ② 节点 1-2 的瓶颈分析规则（只读）。
	public.GET("/hypothesis/bottleneck-plan", func(c *gin.Context) {
		c.JSON(http.StatusOK, controlplane.BuildBottleneckAnalysisPlan())
	})

	// ② 节点 3-6 的假设校验规则（只读）。
	public.GET("/hypothesis/validation-plan", func(c *gin.Context) {
		c.JSON(http.StatusOK, controlplane.BuildHypothesisValidationPlan())
	})

	// ② 节点 7-9 的策略选择与预算分配规则（只读）。
	public.GET("/hypothesis/strategy-plan", func(c *gin.Context) {
		c.JSON(http.StatusOK, controlplane.BuildSearchStrategyPlan())
	})

	// ② 节点 10-14 与 Evaluator 门禁规则（只读）。
	public.GET("/hypothesis/evaluator-plan", func(c *gin.Context) {
		c.JSON(http.StatusOK, controlplane.BuildEvaluatorGatePlan())
	})

	// ③ 节点 2/4 的候选身份与哈希规则（只读）。
	public.GET("/candidate/identity-plan", func(c *gin.Context) {
		c.JSON(http.StatusOK, controlplane.BuildCandidateIdentityPlan())
	})

	// ③-2 物化规则：只写 source/、三道路径检查、只撤销本次改动的回滚（只读）。
	public.GET("/candidate/materialization-plan", func(c *gin.Context) {
		c.JSON(http.StatusOK, controlplane.BuildCandidateMaterializationPlan())
	})

	// ③-3 预筛四态与参数/依赖规则（只读）。
	public.GET("/candidate/prefilter-plan", func(c *gin.Context) {
		c.JSON(http.StatusOK, controlplane.BuildCandidatePrefilterPlan())
	})

	// ③-4 候选层与实验层两层去重、四元组缓存规则（只读）。
	public.GET("/candidate/dedup-cache-plan", func(c *gin.Context) {
		c.JSON(http.StatusOK, controlplane.BuildCandidateDedupCachePlan())
	})

	// ③-5 五级预算与「重试只消耗 Retries」规则（只读）。
	public.GET("/candidate/budget-plan", func(c *gin.Context) {
		c.JSON(http.StatusOK, controlplane.BuildCandidateBudgetPlan())
	})

	// ③-6 执行面端口：三个操作、六个执行态、不含任何评价结论（只读）。
	public.GET("/candidate/dispatcher-plan", func(c *gin.Context) {
		c.JSON(http.StatusOK, controlplane.BuildCandidateDispatcherPlan())
	})

	// ③-7 双收益、评价顺序与 Pareto 资格规则（只读）。
	public.GET("/candidate/evaluation-plan", func(c *gin.Context) {
		c.JSON(http.StatusOK, controlplane.BuildCandidateEvaluationPlan())
	})

	// ③-8 不可变持久化与回传 ② 的六类状态（只读）。
	public.GET("/candidate/persistence-plan", func(c *gin.Context) {
		c.JSON(http.StatusOK, controlplane.BuildCandidatePersistencePlan())
	})

	// 登录：唯一匿名业务端点。
	authSvc := controlplane.NewAuthService(repo, signer)
	public.POST("/auth/login", controlplane.LoginHandler(authSvc))

	// worker 控制协议（register/heartbeat/claim/result + 只读 jobs/workers 视图）。
	// worker 使用独立 X-Worker-Token 鉴权，保持挂公开组、不受业务 Bearer token 影响。
	controlplane.NewWorkerHandler(workerManager, dispatcher, os.Getenv("RSI_WORKER_TOKEN")).Register(public)

	// 业务路由：统一 Bearer token 鉴权（不再信任 X-User-ID/X-User-Role）。
	api := r.Group("/api/v1", controlplane.RequireAuth(signer))

	// 平台配置（LLM 模式与各角色模型，不含密钥）。
	api.GET("/config", func(c *gin.Context) {
		mode := "rule"
		roles := []gateway.ProfileInfo{}
		if runner.LLMEnabled() {
			mode = "llm"
			if mgw != nil {
				roles = mgw.List()
			} else if cfg, ok := llm.ConfigFromEnv(); ok {
				roles = []gateway.ProfileInfo{{Role: llm.RoleDefault, BaseURL: cfg.BaseURL, APIFormat: cfg.APIFormat, Model: cfg.Model, Enabled: true}}
			}
		}
		c.JSON(http.StatusOK, gin.H{"llm_mode": mode, "roles": roles})
	})

	// 模型配置列表（不含 token）。
	api.GET("/model-profiles", func(c *gin.Context) {
		if mgw == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "模型配置未持久化（数据库不可用）"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"profiles": mgw.List()})
	})

	// 新增/更新某角色模型配置（auth_token 加密存储；需管理员权限，§8.5 模型调用权限）。
	api.PUT("/model-profiles/:role", controlplane.RequirePermission(rbac.ActionManageModels), func(c *gin.Context) {
		if mgw == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "模型配置未持久化（数据库不可用）"})
			return
		}
		role := c.Param("role")
		if !isValidRole(role) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "非法角色: " + role})
			return
		}
		var req struct {
			BaseURL        string  `json:"base_url"`
			APIFormat      string  `json:"api_format"`
			Model          string  `json:"model"`
			AuthToken      string  `json:"auth_token"`
			Temperature    float64 `json:"temperature"`
			MaxTokens      int     `json:"max_tokens"`
			TimeoutSeconds int     `json:"timeout_seconds"`
			Enabled        *bool   `json:"enabled"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		if req.BaseURL == "" || req.Model == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "base_url 和 model 不能为空"})
			return
		}
		enabled := true
		if req.Enabled != nil {
			enabled = *req.Enabled
		}
		if err := mgw.UpsertProfile(gateway.ProfileInput{
			Role: role, BaseURL: req.BaseURL, APIFormat: req.APIFormat, Model: req.Model,
			AuthToken: req.AuthToken, Temperature: req.Temperature, MaxTokens: req.MaxTokens,
			TimeoutSeconds: req.TimeoutSeconds, Enabled: enabled,
		}); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		if adminSvc != nil {
			_ = adminSvc.Audit("system", "model.profile.update", role, "OK", "")
		}
		c.JSON(http.StatusOK, gin.H{"status": "OK", "role": role})
	})

	// Meta 优化一轮（D02 §5.2.7：LLM 分析历史提出策略改进）。
	api.POST("/meta/optimize", func(c *gin.Context) {
		if metaSvc == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Meta 优化需要数据库"})
			return
		}
		res, err := metaSvc.RunIteration(c.Request.Context())
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, res)
	})

	// Meta 自动进化调度器状态（是否启用、间隔、上次/下次执行、最近错误）。
	api.GET("/meta/scheduler", func(c *gin.Context) {
		if metaScheduler == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Meta 自动进化需要数据库"})
			return
		}
		c.JSON(http.StatusOK, metaScheduler.Status())
	})

	// 手动触发一轮自动进化（与定时触发同一路径，含并发保护：上一轮未结束返回 409）。
	api.POST("/meta/scheduler/run", func(c *gin.Context) {
		if metaScheduler == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Meta 自动进化需要数据库"})
			return
		}
		res, err := metaScheduler.RunOnce(c.Request.Context())
		if errors.Is(err, controlplane.ErrMetaIterationRunning) {
			c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
			return
		}
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		if res == nil {
			// 历史任务不足时本轮被跳过（不算失败）。
			c.JSON(http.StatusOK, gin.H{"status": "SKIPPED", "reason": "历史任务不足，本轮跳过"})
			return
		}
		c.JSON(http.StatusOK, res)
	})

	// Meta 迭代历史记录（按开始时间倒序，limit 默认 20）。
	api.GET("/meta/iterations", func(c *gin.Context) {
		if metaSvc == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Meta 优化需要数据库"})
			return
		}
		limit := 20
		if v := c.Query("limit"); v != "" {
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				limit = n
			}
		}
		rows, err := metaSvc.ListIterations(limit)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"iterations": rows})
	})

	// 策略列表（版本/状态）。
	api.GET("/meta/strategies", func(c *gin.Context) {
		if metaSvc == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Meta 优化需要数据库"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"strategies": metaSvc.ListStrategies()})
	})

	// 手动晋级策略（人工审批，D02 §10）。
	api.POST("/meta/strategies/:id/promote", func(c *gin.Context) {
		if metaSvc == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Meta 优化需要数据库"})
			return
		}
		version, err := metaSvc.Promote(c.Param("id"))
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		if adminSvc != nil {
			_ = adminSvc.Audit("system", "meta.strategy.promote", c.Param("id"), "OK", "")
		}
		c.JSON(http.StatusOK, gin.H{"status": "OK", "id": c.Param("id"), "version": version})
	})

	// 手动创建策略候选。
	api.POST("/meta/strategies", func(c *gin.Context) {
		if metaSvc == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Meta 优化需要数据库"})
			return
		}
		var req struct {
			Type   string                 `json:"type"`
			Config map[string]interface{} `json:"config"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		s, err := metaSvc.CreateStrategy(req.Type, req.Config)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"id": s.ID, "version": s.Version, "type": string(s.Type)})
	})

	// 程序列表（前端动态加载）。
	api.GET("/programs", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"programs": reg.Programs()})
	})

	// 程序注册（用户接入自己的程序，而不是只能用内置 demo）：
	//   POST   /programs      创建（含 environments / build_spec）
	//   GET    /programs/:id  详情
	//   PUT    /programs/:id  全量更新
	//   DELETE /programs/:id  删除（内置程序不可删）
	programHandler := controlplane.NewProgramHandler(reg, repo)
	programHandler.RegisterEvolutionRoutes(api)
	api.POST("/programs", controlplane.RequirePermission(rbac.ActionCreateProgram), programHandler.Create)
	api.GET("/programs/:id", programHandler.Get)
	api.PUT("/programs/:id", controlplane.RequirePermission(rbac.ActionCreateProgram), programHandler.Update)
	api.DELETE("/programs/:id", controlplane.RequirePermission(rbac.ActionCreateProgram), programHandler.Delete)

	// 程序发现报告（ControlPlane §13.3 discovery-report）。
	api.GET("/programs/:id/discovery-report", func(c *gin.Context) {
		id := c.Param("id")
		if !reg.Exists(id) {
			c.JSON(http.StatusNotFound, gin.H{"error": "未知程序: " + id})
			return
		}
		report, err := reg.Discover(id)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, report)
	})

	// 领域能力操作（D03 §3.5 Component Adapter）。
	// apply_be_config 需 body 传 {"config": {...}}；其余操作 body 可省略。
	api.POST("/programs/:id/component/:op", func(c *gin.Context) {
		id := c.Param("id")
		op := c.Param("op")
		if !reg.Exists(id) {
			c.JSON(http.StatusNotFound, gin.H{"error": "未知程序: " + id})
			return
		}
		var req struct {
			Config map[string]interface{} `json:"config"`
		}
		_ = c.ShouldBindJSON(&req)
		res, err := reg.InvokeDomainOperation(id, op, req.Config)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"status":  res.Status,
			"metrics": res.Metrics,
			"data":    res.Data,
			"error":   res.Error,
		})
	})

	// 构建/测试/验证契约（D03 §3.3 + D06 §4.6：用户输入「怎么编译/测试/验证/部署」）。
	api.GET("/programs/:id/build-spec", func(c *gin.Context) {
		id := c.Param("id")
		if !reg.Exists(id) {
			c.JSON(http.StatusNotFound, gin.H{"error": "未知程序: " + id})
			return
		}
		spec := reg.GetBuildSpec(id)
		c.JSON(http.StatusOK, gin.H{"program_id": id, "build_spec": spec})
	})

	api.PUT("/programs/:id/build-spec", func(c *gin.Context) {
		id := c.Param("id")
		if !reg.Exists(id) {
			c.JSON(http.StatusNotFound, gin.H{"error": "未知程序: " + id})
			return
		}
		var req struct {
			SourceDir     string                     `json:"source_dir"`
			BuildSystem   string                     `json:"build_system"`
			BuildCommand  string                     `json:"build_command"`
			TestCommand   string                     `json:"test_command"`
			ValidationCmd string                     `json:"validation_command"`
			StaticCheck   string                     `json:"static_check_command"`
			DeployType    string                     `json:"deploy_type"`
			DeploySpec    string                     `json:"deploy_spec"`
			Checks        []adapter.CorrectnessCheck `json:"checks"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		spec := &adapter.BuildSpec{
			SourceDir:      req.SourceDir,
			BuildSystem:    req.BuildSystem,
			BuildCommand:   req.BuildCommand,
			TestCommand:    req.TestCommand,
			ValidationCmd:  req.ValidationCmd,
			StaticCheckCmd: req.StaticCheck,
			DeployType:     req.DeployType,
			DeploySpec:     req.DeploySpec,
			Checks:         req.Checks,
		}
		reg.SetBuildSpec(id, spec)
		// 持久化（D06 §4.6 契约应跨重启保留）。
		if persister != nil {
			if err := persister.SaveBuildSpec(id, reg.Name(id), reg.ProgramType(id), reg.SourceType(id), spec); err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": "契约保存失败: " + err.Error()})
				return
			}
		}
		if adminSvc != nil {
			_ = adminSvc.Audit("system", "program.build_spec.update", id, "OK", "")
		}
		c.JSON(http.StatusOK, gin.H{"status": "OK", "program_id": id})
	})

	// 跨文件代码索引（检索增强）：让 AI 在几十万行项目里定位「该改哪里」。
	// 索引按 programID 缓存在内存中，重建时整体替换（旧索引条目被替换，检索无半成品）。
	codeIndexStore := codeindex.NewStore()
	mountCodeIndexRoutes(api, codeIndexStore, reg.Exists)

	// Core 卫生守卫（P7b）：现扫 internal/ 下的 Core 目录，按**绝对零**判定
	// （产品名违规 0 条且禁止依赖边 0 条）。
	// 不缓存 —— 面板的全部价值是「我刚改完，红没红」。扫描根可用 RSI_CORE_HYGIENE_ROOT 覆盖。
	mountCoreHygieneRoutes(api)

	// ---- 治理与管理工作台（组织/用户/角色/适配器/审计，docs ControlPlane §8/§16）----

	// 组织列表。
	api.GET("/organizations", func(c *gin.Context) {
		if adminSvc == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "数据库不可用"})
			return
		}
		orgs, err := adminSvc.ListOrganizations()
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"organizations": orgs})
	})

	// 新建组织。
	api.POST("/organizations", func(c *gin.Context) {
		if adminSvc == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "数据库不可用"})
			return
		}
		var req struct {
			Name string `json:"name"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		if strings.TrimSpace(req.Name) == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "组织名称不能为空"})
			return
		}
		org, err := adminSvc.CreateOrganization(strings.TrimSpace(req.Name))
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		_ = adminSvc.Audit("system", "organization.create", org.ID, "OK", org.Name)
		c.JSON(http.StatusOK, org)
	})

	// 用户列表。
	api.GET("/users", func(c *gin.Context) {
		if adminSvc == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "数据库不可用"})
			return
		}
		users, err := adminSvc.ListUsers()
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"users": users})
	})

	// 新建用户。
	api.POST("/users", func(c *gin.Context) {
		if adminSvc == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "数据库不可用"})
			return
		}
		var req struct {
			Name     string `json:"name"`
			Email    string `json:"email"`
			OrgID    string `json:"org_id"`
			Role     string `json:"role"`
			Password string `json:"password"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		if strings.TrimSpace(req.Name) == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "用户名不能为空"})
			return
		}
		u, err := adminSvc.CreateUserWithPassword(strings.TrimSpace(req.Name), strings.TrimSpace(req.Email),
			strings.TrimSpace(req.OrgID), strings.TrimSpace(req.Role), req.Password)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		_ = adminSvc.Audit("system", "user.create", u.ID, "OK", u.Name)
		c.JSON(http.StatusOK, u)
	})

	// 组织成员关系。
	api.GET("/memberships", func(c *gin.Context) {
		if adminSvc == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "数据库不可用"})
			return
		}
		orgID := c.Query("org_id")
		if orgID == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "缺少 org_id"})
			return
		}
		memberships, err := adminSvc.ListMemberships(orgID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"memberships": memberships})
	})

	// 适配器注册列表（P1：统一数据源 = 内存 manifest + 内存 status，支持 type/language/status 过滤）。
	api.GET("/adapters", func(c *gin.Context) {
		filter := controlplane.AdapterFilter{
			Type:     c.Query("type"),
			Language: c.Query("language"),
			Status:   c.Query("status"),
		}
		adapters := adapterSvc.List(filter)
		if adapters == nil {
			adapters = []controlplane.AdapterInfo{}
		}
		c.JSON(http.StatusOK, gin.H{"adapters": adapters})
	})

	// 单个 Adapter 详情（P2-3 验收：GET /api/v1/adapters/:id 返回兼容性结果等完整字段）。
	api.GET("/adapters/:id", controlplane.GetAdapterHandler(adapterSvc))

	// 上传外部插件制品（tar.gz）→ 存受控本地路径 + 返回 sha256 + 大小（P2）。
	api.POST("/adapters/upload", controlplane.RequirePermission(rbac.ActionManageAdapters), func(c *gin.Context) {
		file, err := c.FormFile("file")
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "缺少上传文件（multipart 字段 file）"})
			return
		}
		if file.Size > remote.MaxArtifactSizeBytes {
			c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("制品超过大小上限 %d 字节", remote.MaxArtifactSizeBytes)})
			return
		}
		src, err := file.Open()
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		defer src.Close()

		dir := filepath.Join(".rsi", "plugins", "uploads")
		if abs, err := filepath.Abs(dir); err == nil {
			dir = abs
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "创建上传目录失败"})
			return
		}
		out, err := os.CreateTemp(dir, "upload-*.tar.gz")
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "创建制品文件失败"})
			return
		}
		defer out.Close()

		h := sha256.New()
		// LimitReader 兜底：即使 Header.Size 被伪造，也绝不多读超过上限 + 1 字节。
		n, err := io.Copy(io.MultiWriter(out, h), io.LimitReader(src, remote.MaxArtifactSizeBytes+1))
		if err != nil {
			_ = os.Remove(out.Name())
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		if n > remote.MaxArtifactSizeBytes {
			_ = os.Remove(out.Name())
			c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("制品超过大小上限 %d 字节", remote.MaxArtifactSizeBytes)})
			return
		}
		if err := out.Close(); err != nil {
			_ = os.Remove(out.Name())
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, controlplane.UploadResult{
			ArtifactURI: out.Name(),
			SHA256:      hex.EncodeToString(h.Sum(nil)),
			SizeBytes:   n,
		})
	})

	// 注册外部插件（P2）：静态失败 400 不落库；动态失败 201 + error 状态 + error_reason 可重试。
	api.POST("/adapters", controlplane.RequirePermission(rbac.ActionManageAdapters), func(c *gin.Context) {
		var req controlplane.RegisterAdapterRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		if strings.TrimSpace(req.AdapterID) == "" || strings.TrimSpace(req.ArtifactURI) == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "adapter_id 与 artifact_uri 不能为空"})
			return
		}
		mf, err := remoteMgr.Register(areg, remote.RegisterSpec{
			AdapterID:   req.AdapterID,
			ArtifactURI: req.ArtifactURI,
			Status:      adapter.StatusEnabled,
		})
		if err != nil {
			if mf != nil {
				// 动态失败：已落库 + error + error_reason，可重试。
				reg.InvalidateResolutions()
				if adminSvc != nil {
					_ = adminSvc.Audit("system", "adapter.register", req.AdapterID, "ERROR", err.Error())
				}
				c.JSON(http.StatusCreated, gin.H{
					"adapter_id":   req.AdapterID,
					"status":       string(adapter.StatusError),
					"error_reason": err.Error(),
				})
				return
			}
			// 静态失败：400，不落库。
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		reg.InvalidateResolutions()
		if adminSvc != nil {
			_ = adminSvc.Audit("system", "adapter.register", req.AdapterID, "OK", "")
		}
		c.JSON(http.StatusCreated, gin.H{"adapter_id": req.AdapterID, "status": string(adapter.StatusEnabled)})
	})

	// 启用/停用 Adapter（P1-4：先落库再改内存 + 失效 Resolve 缓存 + 审计；P2：外部分支走 remote）。
	api.POST("/adapters/:id/enable", controlplane.RequirePermission(rbac.ActionManageAdapters), func(c *gin.Context) {
		id := c.Param("id")
		if remoteMgr.IsManaged(id) {
			// 外部插件：重新拉起 + healthz + 重算兼容性。
			if err := remoteMgr.Retry(areg, id); err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
			reg.InvalidateResolutions()
			if adminSvc != nil {
				_ = adminSvc.Audit("system", "adapter.enable", id, "OK", "")
			}
			c.JSON(http.StatusOK, gin.H{"adapter_id": id, "status": string(adapter.StatusEnabled)})
			return
		}
		setAdapterStatus(c, adapterSvc, reg, adminSvc, id, adapter.StatusEnabled, "adapter.enable")
	})
	api.POST("/adapters/:id/disable", controlplane.RequirePermission(rbac.ActionManageAdapters), func(c *gin.Context) {
		id := c.Param("id")
		if remoteMgr.IsManaged(id) {
			// 外部插件：先终止子进程，再落库 + 内存 disabled。
			if err := remoteMgr.Stop(id); err != nil {
				log.Printf("停止外部插件 %s 失败: %v", id, err)
			}
			if err := adapterSvc.SetStatus(id, adapter.StatusDisabled); err != nil {
				switch {
				case errors.Is(err, adapter.ErrAdapterNotFound):
					c.JSON(http.StatusNotFound, gin.H{"error": "未知 Adapter: " + id})
				case errors.Is(err, controlplane.ErrDBUnavailable):
					c.JSON(http.StatusServiceUnavailable, gin.H{"error": "数据库不可用"})
				default:
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
				}
				return
			}
			reg.InvalidateResolutions()
			if adminSvc != nil {
				_ = adminSvc.Audit("system", "adapter.disable", id, "OK", "")
			}
			c.JSON(http.StatusOK, gin.H{"adapter_id": id, "status": string(adapter.StatusDisabled)})
			return
		}
		setAdapterStatus(c, adapterSvc, reg, adminSvc, id, adapter.StatusDisabled, "adapter.disable")
	})

	// 审计日志（最近 limit 条）。
	api.GET("/audit-logs", func(c *gin.Context) {
		if adminSvc == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "数据库不可用"})
			return
		}
		limit := 200
		if v := c.Query("limit"); v != "" {
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				limit = n
			}
		}
		logs, err := adminSvc.ListAuditLogs(limit)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"logs": logs})
	})

	// RBAC 角色列表。
	api.GET("/roles", func(c *gin.Context) {
		if adminSvc == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "数据库不可用"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"roles": adminSvc.ListRoles()})
	})

	// 程序版本列表（从 DB 读取，空数组不报错）。
	api.GET("/programs/:id/versions", func(c *gin.Context) {
		if repo == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "数据库不可用"})
			return
		}
		id := c.Param("id")
		versions, err := repo.ListProgramVersions("prg_" + id)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"versions": versions})
	})

	// ---- 知识库（D05 §10.3 检索维度：pattern/issue/history）----

	api.GET("/knowledge", func(c *gin.Context) {
		var items []*knowledge.Knowledge
		switch c.Query("type") {
		case "pattern":
			items = knowledgeSvc.ListByType(knowledge.TypeValidatedPattern)
		case "issue":
			items = knowledgeSvc.ListByType(knowledge.TypeStructuredFact)
		default:
			items = knowledgeSvc.ListAll()
		}
		if items == nil {
			items = []*knowledge.Knowledge{}
		}
		c.JSON(http.StatusOK, gin.H{"items": items})
	})

	// ---- 资源中心（Worker 池/计算配额/产物存储）----

	api.GET("/workers", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"workers": workerManager.List()})
	})

	api.GET("/quotas", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"allocations": quotaAllocations})
	})

	api.GET("/artifacts", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"artifacts": artifactManager.List()})
	})

	// 任务列表。
	api.GET("/optimization/tasks", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"tasks": runner.List()})
	})

	// 创建任务。
	api.POST("/optimization/tasks", func(c *gin.Context) {
		var req controlplane.CreateTaskRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		task, err := runner.Create(req)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		if adminSvc != nil {
			_ = adminSvc.Audit("system", "optimization.task.create", task.TaskID, "OK", "")
		}
		// 环境隔离告警（不阻断创建）：runtime/client 同环境时压测数据会被资源竞争污染。
		// 无告警时返回空数组，前端可按 warnings 长度决定是否提示。
		c.JSON(http.StatusAccepted, gin.H{
			"task_id":  task.TaskID,
			"warnings": reg.EnvironmentWarnings(task.ProgramID),
		})
	})

	// 任务详情。
	api.GET("/optimization/tasks/:id", func(c *gin.Context) {
		task, ok := runner.Get(c.Param("id"))
		if !ok {
			c.JSON(http.StatusNotFound, gin.H{"error": "task not found"})
			return
		}
		c.JSON(http.StatusOK, task)
	})

	// 取消任务。
	api.POST("/optimization/tasks/:id/cancel", func(c *gin.Context) {
		if runner.Cancel(c.Param("id")) {
			c.JSON(http.StatusOK, gin.H{"status": "CANCELLED"})
			return
		}
		c.JSON(http.StatusConflict, gin.H{"error": "任务不可取消"})
	})

	// ---- 最终方案导出（最终方案卡片：完整配置 JSON + 源码 patch 下载）----
	// GET /api/v1/tasks/:id/final-config → 采纳候选的完整配置（Content-Disposition 附件）
	// GET /api/v1/tasks/:id/final-patch  → 采纳候选的源码 patch 文本（Artifact SOURCE）
	controlplane.NewFinalReportHandler(repo, artifactManager).Register(api)

	// 任务 Agent 事件回放：GET /api/v1/tasks/:id/events（全量历史事件，按 seq 升序）。
	// 与 SSE（/optimization/tasks/:id/events）互补：SSE 只推实时，回放读落库事实，
	// 供前端「进化可视化」回放历史任务（DB 不可用时回退内存态快照）。
	controlplane.NewTaskEventHandler(repo, runner.EventHistory).Register(api)

	// 任务 Agent 事件流（SSE）。
	api.GET("/optimization/tasks/:id/events", func(c *gin.Context) {
		id := c.Param("id")
		hist, ch, cancel, ok := runner.Subscribe(id)
		if !ok {
			// 任务不在本进程运行态（已完成 / 历史任务 / 进程重启后）。
			//
			// 旧实现一律 404 —— 但任务存在与否和「是否正在本进程跑」是两件事：页面对任何
			// 非活跃任务订阅 SSE 都会拿到 404，devtools 里刷出一片红色 404，前端也容易
			// 误判成「事件通道异常，正在重试」。这里改为：能读到落库事件就正常推完历史
			// 再关闭连接（200），只有任务确实不存在才 404。
			if serveTaskEventBacklog(c, repo, id) {
				return
			}
			c.JSON(http.StatusNotFound, gin.H{"error": "task not found"})
			return
		}
		defer cancel()

		c.Writer.Header().Set("Content-Type", "text/event-stream")
		c.Writer.Header().Set("Cache-Control", "no-cache")
		c.Writer.Header().Set("Connection", "keep-alive")
		c.Writer.Header().Set("X-Accel-Buffering", "no")
		c.Status(http.StatusOK)

		flusher := c.Writer
		for _, e := range hist {
			sseWrite(c.Writer, e)
		}
		flusher.Flush()

		heartbeat := time.NewTicker(15 * time.Second)
		defer heartbeat.Stop()

		for {
			select {
			case e, open := <-ch:
				if !open {
					return
				}
				sseWrite(c.Writer, e)
				flusher.Flush()
			case <-heartbeat.C:
				_, _ = fmt.Fprint(c.Writer, ": ping\n\n")
				flusher.Flush()
			case <-c.Request.Context().Done():
				return
			}
		}
	})

	// 任务 Agent 事件聚合流（SSE）：GET /api/v1/optimization/events/stream?tasks=id1,id2
	//
	// 一条连接订阅多个任务，事件帧里带 task_id；某个任务结束只发 task-closed 帧，
	// 不影响其它任务。大屏从「N 个任务 = N 条长连接」降到 1 条（HTTP/1.1 同域并发仅 6 条）。
	// 原有单任务端点 /optimization/tasks/:id/events 保持不变（任务详情页仍在用）。
	controlplane.NewAggregateEventHandler(runner).Register(api)

	// 检查点与断点续跑：
	//   POST /api/v1/tasks/:id/resume      → 从最新检查点续跑（返回 resumed_from_round / evals_restored）
	//   GET  /api/v1/tasks/:id/checkpoints → 列出检查点（round / created_at / evals 数）
	controlplane.NewCheckpointHandler(runner, repo).Register(api)

	// 监听地址可用 RSI_WEB_ADDR 覆盖（默认 :8088）。
	// 为什么需要：本机/CI 上常已有实例占用 8088，能用环境变量另起一个实例做验证
	// （例如 RSI_WEB_ADDR=:8099），而不必先杀掉正在跑的开发服务。
	addr := ":8088"
	if v := strings.TrimSpace(os.Getenv("RSI_WEB_ADDR")); v != "" {
		addr = v
	}
	log.Printf("rsi-web 工作台启动于 http://127.0.0.1%s", addr)

	// 优雅关停：收到 SIGINT/SIGTERM 或监听失败时，显式终止全部外部插件子进程，避免孤儿。
	srv := &http.Server{Addr: addr, Handler: r}
	errCh := make(chan error, 1)
	go func() {
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			errCh <- err
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)

	select {
	case err := <-errCh:
		log.Printf("启动失败: %v", err)
		if metaScheduler != nil {
			metaScheduler.Stop()
		}
		remoteMgr.StopAll()
	case <-stop:
		log.Printf("收到关停信号，正在停止外部插件…")
		if metaScheduler != nil {
			metaScheduler.Stop()
		}
		remoteMgr.StopAll()
		_ = srv.Shutdown(context.Background())
	}
}
