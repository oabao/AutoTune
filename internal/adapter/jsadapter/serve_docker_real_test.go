package jsadapter

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"rsi-platform/internal/adapter"
)

// 本文件是 T5-4：容器 serve 的**真机**验证（真实 docker daemon，不是假 docker 脚本）。
//
// 为什么必须有这一层：T5-1/T5-2/T5-3 的单测大量依赖 RSI_DOCKER_BIN 假 docker，
// 它们能证明「参数拼装正确」，但证明不了「容器真的起来了、宿主真的能访问、
// 停掉真的没残留、起不来时真的报错」。本文件的每条断言都对应设计文档
// docs/design/container-serve-design.md §6 的 V1 / V4 条目。
//
// 门禁：默认跳过，只有 RSI_REAL_DOCKER=1 才跑（常规 `go test ./...` 不会被容器拖慢）：
//
//	RSI_REAL_DOCKER=1 CGO_ENABLED=0 go test ./internal/adapter/jsadapter/ -run TestRealDocker -v -timeout 15m
//
// 真机跑得慢（每次 Start 都要 docker run + 就绪门禁轮询），单测 timeout 必须给足。

const (
	// realDockerGateEnv 是真机验证总开关。
	realDockerGateEnv = "RSI_REAL_DOCKER"
	// realNodeImage 是本机已存在的 node 镜像（避免真机测试触发拉取）。
	realNodeImage = "docker.1ms.run/library/node:20-alpine"
	// realContainerWorkDir 是容器内工作目录（与执行层缺省值一致）。
	realContainerWorkDir = "/rsi/work"
)

// requireRealDocker 在「不允许真机验证」时跳过测试，并确保 docker / 镜像确实可用。
//
// 三种跳过情形（都不算失败）：没开开关、没有 docker CLI、daemon 不可用、镜像不在本地。
// 镜像不在本地时**不自动拉取**：真机测试只验证代码路径，不该把时间花在网络上。
func requireRealDocker(t *testing.T, image string) {
	t.Helper()
	if strings.TrimSpace(os.Getenv(realDockerGateEnv)) != "1" {
		t.Skipf("需 %s=1 才跑真机 docker 验证（常规 go test 不应拉起容器）", realDockerGateEnv)
	}
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skipf("找不到 docker CLI，跳过真机验证: %v", err)
	}
	if out, err := exec.Command("docker", "info", "--format", "{{.ServerVersion}}").CombinedOutput(); err != nil {
		t.Skipf("docker daemon 不可用，跳过真机验证: %v\n%s", err, out)
	}
	if out, err := exec.Command("docker", "image", "inspect", "--format", "{{.Id}}", image).CombinedOutput(); err != nil {
		t.Skipf("本地缺少镜像 %s（真机验证不自动拉取）: %v\n%s", image, err, out)
	}
}

// runDockerCLI 执行一条 docker 命令，失败即 t.Fatalf（用于断言前必须成功的动作）。
func runDockerCLI(t *testing.T, args ...string) string {
	t.Helper()
	out, err := exec.Command("docker", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("docker %s 失败: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

// dockerOutput 执行一条 docker 命令并返回输出（失败只记日志，由调用方断言输出内容）。
func dockerOutput(t *testing.T, args ...string) string {
	t.Helper()
	out, err := exec.Command("docker", args...).CombinedOutput()
	if err != nil {
		t.Logf("docker %s 非零退出（输出仍可用）: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

// repoPath 返回仓库内相对路径的绝对形式（package 目录是 internal/adapter/jsadapter）。
func repoPath(t *testing.T, rel string) string {
	t.Helper()
	abs, err := filepath.Abs(filepath.Join("..", "..", "..", rel))
	if err != nil {
		t.Fatalf("解析仓库路径 %s 失败: %v", rel, err)
	}
	if st, serr := os.Stat(abs); serr != nil || !st.IsDir() {
		t.Fatalf("仓库目录不存在: %s", abs)
	}
	return abs
}

// realRuntimeEnv 构造真机 docker 运行环境（与设计文档 §6 的示例一致）。
func realRuntimeEnv(memLimitMB int) *adapter.Environment {
	return &adapter.Environment{
		Kind:       adapter.EnvDocker,
		Image:      realNodeImage,
		WorkDir:    realContainerWorkDir,
		CPULimit:   1,
		MemLimitMB: memLimitMB,
	}
}

// httpGetReal 发起一次真实 HTTP GET（显式禁用代理：容器端口只存在于 loopback）。
func httpGetReal(url string, timeout time.Duration) (int, string, error) {
	client := &http.Client{
		Timeout:   timeout,
		Transport: &http.Transport{Proxy: nil},
	}
	resp, err := client.Get(url)
	if err != nil {
		return 0, "", err
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	return resp.StatusCode, string(body), nil
}

// dataString 读取 Result.Data 里的字符串字段（缺失或类型不符 → 空串）。
func dataString(data map[string]interface{}, key string) string {
	if data == nil {
		return ""
	}
	if v, ok := data[key].(string); ok {
		return v
	}
	return ""
}

// dataInt 读取 Result.Data 里的整数字段（缺失或类型不符 → 0）。
func dataInt(data map[string]interface{}, key string) int {
	if data == nil {
		return 0
	}
	switch v := data[key].(type) {
	case int:
		return v
	case int64:
		return int(v)
	case float64:
		return int(v)
	}
	return 0
}

// workloadResult 是 js-demo GET / 的响应体（只取本测试断言用到的字段）。
type workloadResult struct {
	Status      string `json:"status"`
	Checksum    string `json:"checksum"`
	Correctness bool   `json:"correctness"`
	Size        int    `json:"size"`
	Workers     int    `json:"workers"`
}

// decodeWorkload 解析 js-demo 的负载结果 JSON。
func decodeWorkload(t *testing.T, body string) workloadResult {
	t.Helper()
	var res workloadResult
	if err := json.Unmarshal([]byte(strings.TrimSpace(body)), &res); err != nil {
		t.Fatalf("解析负载结果 JSON 失败: %v\n原文: %s", err, body)
	}
	return res
}

// containerMounts 返回 `docker inspect -f '{{json .Mounts}}'` 解析后的挂载列表。
func containerMounts(t *testing.T, name string) []map[string]interface{} {
	t.Helper()
	out := strings.TrimSpace(dockerOutput(t, "inspect", "-f", "{{json .Mounts}}", name))
	var mounts []map[string]interface{}
	if err := json.Unmarshal([]byte(out), &mounts); err != nil {
		t.Fatalf("解析容器 %s 的 Mounts 失败: %v\n原文: %s", name, err, out)
	}
	return mounts
}

// serveContainersByLabel 返回当前 docker 上所有 serve 容器（`docker ps -a` 单行摘要）。
func serveContainersByLabel(t *testing.T) []string {
	t.Helper()
	out := strings.TrimSpace(dockerOutput(t, "ps", "-a",
		"--filter", "label="+adapter.ServeLabelManaged+"=rsi",
		"--filter", "label="+adapter.ServeLabelRole+"=serve",
		"--format", "{{.Names}} {{.Ports}} {{.Status}}"))
	if out == "" {
		return nil
	}
	return strings.Split(out, "\n")
}

// TestRealDockerJSServeEndToEnd 是 V1 主场景：js-demo + node 容器。
//
// 逐条对应设计文档 §6 V1 的断言 1~5：
//  1. Start SUCCESS + container_id/host_port 非空 + ProcessID==0
//  2. 宿主 GET /healthz → 200 且 body 含 "ok"
//  3. docker inspect Running==true + HealthCheck==HEALTHY
//  4. GET / 两次：checksum 相同且 correctness==true（证明服务不是空壳）
//  5. Stop 后 `docker ps -a --filter name=<name>` 为空（无残留）
func TestRealDockerJSServeEndToEnd(t *testing.T) {
	requireRealDocker(t, realNodeImage)

	dir := repoPath(t, filepath.Join("examples", "js-demo"))
	a := New()
	ctx := &adapter.Context{
		ProgramID: "js-demo",
		TaskID:    "verify-t1",
		WorkDir:   dir,
		Configuration: map[string]interface{}{
			"mode_flag": "--mode",
			"size":      100000,
			"workers":   2,
		},
		Environments: &adapter.ProgramEnvironments{Runtime: realRuntimeEnv(256)},
	}

	var name string
	started := false
	t.Cleanup(func() {
		if started {
			if _, err := a.Stop(ctx); err != nil {
				t.Logf("清理 Stop 失败: %v", err)
			}
		}
		if name != "" {
			_ = exec.Command("docker", "rm", "-f", name).Run()
		}
	})

	res, err := a.Start(ctx)
	if err != nil {
		t.Fatalf("Start 返回 error: %v", err)
	}
	if res.Status != adapter.StatusSuccess {
		t.Fatalf("Start 失败: %s", res.Error)
	}
	started = true
	name = dataString(res.Data, "container_name")
	if name == "" {
		t.Fatalf("Start 成功但 Data 里没有 container_name: %+v", res.Data)
	}
	t.Logf("容器已启动: name=%s data=%+v", name, res.Data)

	// —— 断言 1：结果字段（容器身份只走 Data，ProcessID 必须为 0）——
	if id := dataString(res.Data, "container_id"); id == "" {
		t.Errorf("Data[container_id] 为空（无法追踪容器）")
	}
	hostPort := dataInt(res.Data, "host_port")
	if hostPort <= 0 {
		t.Fatalf("Data[host_port]=%d，宿主端口未发布", hostPort)
	}
	if res.ProcessID != 0 {
		t.Errorf("容器模式 Result.ProcessID 必须为 0（实际 %d）：容器没有常驻宿主 PID，上层误用会指向错误进程", res.ProcessID)
	}
	endpoint := dataString(res.Data, "endpoint")
	if endpoint != "127.0.0.1:"+strconv.Itoa(hostPort) {
		t.Errorf("Data[endpoint]=%q 与 host_port=%d 不一致", endpoint, hostPort)
	}
	if ro, ok := res.Data["mount_readonly"].(bool); !ok || !ro {
		t.Errorf("Data[mount_readonly] 应为 true（serve 默认只读挂载 work_dir），实际 %v", res.Data["mount_readonly"])
	}

	t.Logf("serve 容器概览（真机输出）:\n%s",
		strings.Join(serveContainersByLabel(t), "\n"))

	// —— 断言 2：宿主真的能访问到容器内服务 ——
	code, body, herr := httpGetReal("http://"+endpoint+"/healthz", 5*time.Second)
	if herr != nil {
		t.Fatalf("宿主 GET %s/healthz 失败: %v", endpoint, herr)
	}
	if code != http.StatusOK {
		t.Fatalf("GET /healthz 状态码 %d（期望 200），body=%s", code, body)
	}
	if !strings.Contains(body, "ok") {
		t.Fatalf("GET /healthz body 不含 \"ok\": %s", body)
	}
	t.Logf("GET http://%s/healthz → %d %s", endpoint, code, strings.TrimSpace(body))

	// —— 断言 3：docker inspect 与适配器 HealthCheck 的判定一致 ——
	running := strings.TrimSpace(dockerOutput(t, "inspect", "-f", "{{.State.Running}}", name))
	if running != "true" {
		t.Fatalf("docker inspect State.Running=%q（期望 true）", running)
	}
	health, herr2 := a.HealthCheck(ctx)
	if herr2 != nil {
		t.Fatalf("HealthCheck 返回 error: %v", herr2)
	}
	if health.Health != adapter.HealthHealthy {
		t.Fatalf("HealthCheck=%s（期望 HEALTHY），detail=%v", health.Health, health.Data["health_detail"])
	}
	t.Logf("HealthCheck=%s detail=%v", health.Health, health.Data["health_detail"])

	// —— 断言 4：业务正确性（两次结果必须一致，否则说明端口通了但服务没真干活）——
	firstCode, firstBody, ferr := httpGetReal("http://"+endpoint+"/", 60*time.Second)
	if ferr != nil {
		t.Fatalf("第一次 GET / 失败: %v", ferr)
	}
	if firstCode != http.StatusOK {
		t.Fatalf("第一次 GET / 状态码 %d，body=%s", firstCode, firstBody)
	}
	first := decodeWorkload(t, firstBody)

	secondCode, secondBody, serr := httpGetReal("http://"+endpoint+"/", 60*time.Second)
	if serr != nil {
		t.Fatalf("第二次 GET / 失败: %v", serr)
	}
	if secondCode != http.StatusOK {
		t.Fatalf("第二次 GET / 状态码 %d，body=%s", secondCode, secondBody)
	}
	second := decodeWorkload(t, secondBody)

	t.Logf("GET / #1 → %s", strings.TrimSpace(firstBody))
	t.Logf("GET / #2 → %s", strings.TrimSpace(secondBody))
	if !first.Correctness || !second.Correctness {
		t.Fatalf("correctness 必须为 true：first=%v second=%v", first.Correctness, second.Correctness)
	}
	if first.Checksum == "" || first.Checksum != second.Checksum {
		t.Fatalf("两次 checksum 不一致（%q vs %q）：服务可能在产出假数据", first.Checksum, second.Checksum)
	}
	if first.Size != 100000 || first.Workers != 2 {
		t.Errorf("负载参数未生效：size=%d workers=%d（期望 100000 / 2）", first.Size, first.Workers)
	}
	if logs := dockerOutput(t, "logs", "--tail", "20", name); strings.TrimSpace(logs) != "" {
		t.Logf("docker logs --tail 20 %s:\n%s", name, strings.TrimSpace(logs))
	}

	// —— 断言 5：Stop 之后真的一点残留都没有 ——
	if _, err := a.Stop(ctx); err != nil {
		t.Fatalf("Stop 返回 error: %v", err)
	}
	started = false
	leftover := strings.TrimSpace(dockerOutput(t, "ps", "-a", "--filter", "name="+name, "--format", "{{.Names}}"))
	if leftover != "" {
		t.Fatalf("Stop 之后容器仍残留: %s", leftover)
	}
	t.Logf("Stop 后 `docker ps -a --filter name=%s` 为空（无残留）", name)
}

// TestRealDockerJSServeMissingModeFlagIsRejected 是 V1 的**反向验证**（防假数据，最重要的一条）。
//
// 手法：不传 mode_flag（= 复现 D-1：命令里没有 --mode=serve），js-demo 会走默认 once
// 分支，跑完一轮负载立刻 exit=0。这种容器**必须在就绪门禁处被判失败**——
// 如果这条也能 Start 成功，说明就绪门禁是假的（会为「1 秒就死的服务」产出成功结果）。
func TestRealDockerJSServeMissingModeFlagIsRejected(t *testing.T) {
	requireRealDocker(t, realNodeImage)

	dir := repoPath(t, filepath.Join("examples", "js-demo"))
	a := New()
	// ProgramID 取得独一无二，便于断言「失败路径没留下容器」。
	const programID = "js-demo-nomode"
	ctx := &adapter.Context{
		ProgramID: programID,
		TaskID:    "verify-t1-reverse",
		WorkDir:   dir,
		// 故意不传 mode_flag：命令退化为 `node ./index.js --size=... --workers=2`。
		Configuration: map[string]interface{}{
			"size":    100000,
			"workers": 2,
		},
		Environments: &adapter.ProgramEnvironments{Runtime: realRuntimeEnv(256)},
	}
	t.Cleanup(func() {
		_, _ = a.Stop(ctx)
		for _, line := range serveContainersByLabel(t) {
			if strings.Contains(line, programID) {
				fields := strings.Fields(line)
				if len(fields) > 0 {
					_ = exec.Command("docker", "rm", "-f", fields[0]).Run()
				}
			}
		}
	})

	res, err := a.Start(ctx)
	if err != nil {
		t.Fatalf("Start 返回 error: %v", err)
	}
	if res.Status == adapter.StatusSuccess {
		t.Fatalf("去掉 --mode=serve 后 Start 竟然成功：就绪门禁是假的（会为跑完即退的程序产出成功结果）\nData=%+v", res.Data)
	}
	t.Logf("去掉 --mode=serve 后 Start 正确失败，错误体原文:\n%s", res.Error)

	// 错误必须同时给出「为什么」和「证据」：exit=0 提示 + 容器最后日志。
	for _, want := range []string{"立即以 exit=0 退出", "checksum"} {
		if !strings.Contains(res.Error, want) {
			t.Errorf("错误体缺少 %q（错误信息必须可操作：既要说明原因，也要带容器日志）\n实际: %s", want, res.Error)
		}
	}
	leftovers := dockerOutput(t, "ps", "-a", "--filter", "label="+adapter.ServeLabelProgram+"="+programID, "--format", "{{.Names}}")
	if strings.TrimSpace(leftovers) != "" {
		t.Fatalf("就绪失败路径必须清理容器，实际残留: %s", strings.TrimSpace(leftovers))
	}
}

// TestRealDockerReapServeOrphanContainer 覆盖 V1-7：孤儿回收（L3 兜底）。
//
// 两条判定都要证明（见 container.go shouldReapServe）：
//   - owner pid 存活 → **不回收**（否则会把正在跑的服务误杀）；
//   - owner pid 已死 → 立即回收，不看 TTL（这才是「平台进程被 kill -9 后的遗留」）。
//
// 真机做法：先 Start 一个容器（owner = 本测试进程，存活），`docker kill` 它模拟
// 「容器残留」；再由 `docker run` 造一个 owner pid 已死的遗留容器（标签与 ServeLabels
// 一致，pid 取自一个已退出的子进程）。
func TestRealDockerReapServeOrphanContainer(t *testing.T) {
	requireRealDocker(t, realNodeImage)

	dir := repoPath(t, filepath.Join("examples", "js-demo"))
	a := New()
	ctx := &adapter.Context{
		ProgramID: "js-demo-reap",
		TaskID:    "verify-t1-reap",
		WorkDir:   dir,
		Configuration: map[string]interface{}{
			"mode_flag": "--mode",
			"size":      10000,
			"workers":   1,
		},
		Environments: &adapter.ProgramEnvironments{Runtime: realRuntimeEnv(256)},
	}

	var liveName string
	started := false
	t.Cleanup(func() {
		if started {
			_, _ = a.Stop(ctx)
		}
		if liveName != "" {
			_ = exec.Command("docker", "rm", "-f", liveName).Run()
		}
	})

	res, err := a.Start(ctx)
	if err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("前置条件失败：Start 未成功（err=%v, status=%s, error=%s）", err, res.Status, res.Error)
	}
	started = true
	liveName = dataString(res.Data, "container_name")
	t.Logf("存活容器（owner=本测试进程 pid=%d）: %s", os.Getpid(), liveName)

	rt, rerr := adapter.ContainerRuntimeFor(adapter.EnvDocker)
	if rerr != nil {
		t.Fatalf("获取容器运行时失败: %v", rerr)
	}

	// 模拟「容器残留在机器上但已不运行」：docker kill（不删除）。
	runDockerCLI(t, "kill", liveName)
	t.Logf("已 docker kill %s（模拟平台崩溃后的残留容器，owner pid 仍存活）", liveName)

	before := serveContainersByLabel(t)
	t.Logf("回收前 `docker ps -a --filter label=rsi.role=serve`:\n%s", strings.Join(before, "\n"))

	reapedLive, rerr := rt.ReapServe(context.Background(), adapter.ReapOptions{})
	if rerr != nil {
		t.Fatalf("ReapServe 失败: %v", rerr)
	}
	for _, n := range reapedLive {
		if n == liveName {
			t.Fatalf("ReapServe 误杀 owner 仍存活的容器 %s（会把正在跑的服务干掉）", liveName)
		}
	}

	// 造真正的「平台进程已死」遗留容器：owner=<hostname>/<已退出进程的 pid>。
	host, herr := os.Hostname()
	if herr != nil || strings.TrimSpace(host) == "" {
		t.Fatalf("取本机 hostname 失败: %v", herr)
	}
	deadPID := exitedPID(t)
	orphan := "rsi-serve-orphan-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	runDockerCLI(t, "run", "-d", "--name", orphan,
		"--label", adapter.ServeLabelManaged+"=rsi",
		"--label", adapter.ServeLabelRole+"=serve",
		"--label", adapter.ServeLabelProgram+"=js-demo-reap",
		"--label", adapter.ServeLabelTask+"=verify-t1-reap",
		"--label", adapter.ServeLabelOwner+"="+host+"/"+strconv.Itoa(deadPID),
		"--label", adapter.ServeLabelCreatedAt+"="+strconv.FormatInt(time.Now().Unix(), 10),
		realNodeImage, "sh", "-c", "sleep 600")
	t.Cleanup(func() { _ = exec.Command("docker", "rm", "-f", orphan).Run() })
	t.Logf("已造遗留容器 %s（owner=%s/%d，该 pid 已退出 → 平台进程已死）", orphan, host, deadPID)

	reaped, rerr := rt.ReapServe(context.Background(), adapter.ReapOptions{})
	if rerr != nil {
		t.Fatalf("ReapServe 失败: %v", rerr)
	}
	t.Logf("ReapServe 返回被回收的容器: %v", reaped)

	found := false
	for _, n := range reaped {
		if n == orphan {
			found = true
		}
	}
	if !found {
		t.Fatalf("ReapServe 没有回收 owner pid 已死的遗留容器 %s（返回值: %v）", orphan, reaped)
	}
	if left := strings.TrimSpace(dockerOutput(t, "ps", "-a", "--filter", "name="+orphan, "--format", "{{.Names}}")); left != "" {
		t.Fatalf("遗留容器 %s 仍在 docker 里（ReapServe 只报告未删除）", left)
	}

	after := serveContainersByLabel(t)
	t.Logf("回收后 `docker ps -a --filter label=rsi.role=serve`:\n%s", strings.Join(after, "\n"))

	// 存活容器（owner 还活着）必须仍在：回收判定的「先看 owner pid」生效。
	if still := strings.TrimSpace(dockerOutput(t, "ps", "-a", "--filter", "name="+liveName, "--format", "{{.Names}}")); still == "" {
		t.Fatalf("owner 仍存活的容器 %s 被误删", liveName)
	}
	for _, line := range after {
		if strings.Contains(line, orphan) {
			t.Fatalf("回收后仍能看到遗留容器: %s", line)
		}
	}
}

// exitedPID 返回一个「已经退出」的子进程 pid，用于伪造 owner 已死的遗留容器。
func exitedPID(t *testing.T) int {
	t.Helper()
	cmd := exec.Command("/bin/sh", "-c", "exit 0")
	if err := cmd.Start(); err != nil {
		t.Fatalf("启动辅助进程失败: %v", err)
	}
	pid := cmd.Process.Pid
	if err := cmd.Wait(); err != nil {
		t.Fatalf("等待辅助进程退出失败: %v", err)
	}
	return pid
}

// TestRealDockerJSServeOOMCrash 覆盖 V1-8：内存上限过低时服务的真实表现。
//
// 真机事实（本机 docker 29.8.2 / node:20-alpine 实测）：js-demo 的 /healthz 不分配内存，
// 而负载在**请求时**才分配（worker 线程 + 分片），所以：
//   - Start（只探 /healthz）会成功；
//   - 一次 GET /（workers=64，32MB 上限）会把容器打挂：State.OOMKilled=true / exit=137；
//   - 此后 HealthCheck 必须给出 UNHEALTHY，且 detail 里带「mem_limit_mb=32 过小」。
//
// 这条证明的是「OOM 的**错误映射**是真的」（ServeFailureHint 的 OOM 分支），
// 而不是「OOM 发生在就绪门禁里」——后者在 js-demo 上物理上不会发生。
func TestRealDockerJSServeOOMCrash(t *testing.T) {
	requireRealDocker(t, realNodeImage)

	dir := repoPath(t, filepath.Join("examples", "js-demo"))
	a := New()
	ctx := &adapter.Context{
		ProgramID: "js-demo-oom",
		TaskID:    "verify-t1-oom",
		WorkDir:   dir,
		Configuration: map[string]interface{}{
			"mode_flag": "--mode",
			// 64 个 worker 线程 + 大负载，保证在 32MB 上限下被 OOM kill（已真机确认）。
			"size":    1000000,
			"workers": 64,
		},
		Environments: &adapter.ProgramEnvironments{Runtime: realRuntimeEnv(32)},
	}

	var name string
	started := false
	t.Cleanup(func() {
		if started {
			_, _ = a.Stop(ctx)
		}
		if name != "" {
			_ = exec.Command("docker", "rm", "-f", name).Run()
		}
	})

	res, err := a.Start(ctx)
	if err != nil {
		t.Fatalf("Start 返回 error: %v", err)
	}
	if res.Status != adapter.StatusSuccess {
		t.Fatalf("Start 失败（/healthz 不分配内存，应能就绪）: %s", res.Error)
	}
	started = true
	name = dataString(res.Data, "container_name")
	endpoint := dataString(res.Data, "endpoint")
	t.Logf("serve 容器 %s 就绪（mem_limit=32MB），开始触发 OOM", name)

	// 触发负载：容器极可能在响应前被 OOM kill → 连接被重置（错误或空响应都算预期）。
	code, body, gerr := httpGetReal("http://"+endpoint+"/", 120*time.Second)
	t.Logf("GET /（workers=64, size=1000000, mem=32MB）→ code=%d err=%v body=%.200s", code, gerr, body)

	// 等容器真正退出（OOM kill 到 docker 记账有延迟）。
	state := ""
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		state = strings.TrimSpace(dockerOutput(t, "inspect", "-f", "{{.State.Running}}|{{.State.ExitCode}}|{{.State.OOMKilled}}", name))
		if strings.HasPrefix(state, "false|") {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	t.Logf("docker inspect -f '{{.State.Running}}|{{.State.ExitCode}}|{{.State.OOMKilled}}' → %s", state)
	if !strings.HasPrefix(state, "false|") {
		t.Fatalf("容器没有被 OOM kill（状态 %q）：OOM 用例前提失效，请检查内存上限是否真的生效", state)
	}
	if !strings.HasSuffix(state, "|true") {
		t.Fatalf("容器退出但不是 OOM（状态 %q）：期望 OOMKilled=true", state)
	}
	if !strings.Contains(state, "|137|") {
		t.Errorf("OOM 退出码应为 137（SIGKILL），实际状态 %q", state)
	}

	health, herr := a.HealthCheck(ctx)
	if herr != nil {
		t.Fatalf("HealthCheck 返回 error: %v", herr)
	}
	detail, _ := health.Data["health_detail"].(string)
	t.Logf("OOM 后 HealthCheck=%s detail=%s", health.Health, detail)
	if health.Health != adapter.HealthUnhealthy {
		t.Fatalf("OOM 后 HealthCheck=%s（期望 UNHEALTHY）", health.Health)
	}
	for _, want := range []string{"OOM", "mem_limit_mb=32"} {
		if !strings.Contains(detail, want) {
			t.Errorf("health_detail 缺少 %q（OOM 必须被翻译成可操作提示）\n实际: %s", want, detail)
		}
	}
}

// TestRealDockerServeReadOnlyWorkDirEROFS 覆盖 V4 的 EROFS 用例。
//
// 两段式（缺一不可）：
//  1. 一个启动时要写 work_dir 的程序 + 默认只读挂载 → Start 必须失败，错误含
//     「只读方式挂载 work_dir」与 RSI_SERVE_MOUNT_RW=1 的出路；
//  2. 设 RSI_SERVE_MOUNT_RW=1 后重试 → 挂载真的变成 rw（用 docker inspect 断言 RW=true）。
func TestRealDockerServeReadOnlyWorkDirEROFS(t *testing.T) {
	requireRealDocker(t, realNodeImage)

	// 夹具：启动时先写 ./out.txt，再监听端口（写失败即致命错误 → 容器立刻退出）。
	dir := t.TempDir()
	fixture := `'use strict';
const fs = require('fs');
const http = require('http');
fs.writeFileSync('./out.txt', 'x');
http.createServer((req, res) => {
  res.writeHead(200, {'Content-Type': 'application/json'});
  res.end('{"status":"ok","checksum":"ro","correctness":true}');
}).listen(8080, '0.0.0.0');
`
	if err := os.WriteFile(filepath.Join(dir, "index.js"), []byte(fixture), 0o644); err != nil {
		t.Fatalf("写入夹具失败: %v", err)
	}
	newCtx := func() *adapter.Context {
		return &adapter.Context{
			ProgramID:     "js-ro-fixture",
			TaskID:        "verify-t4-erofs",
			WorkDir:       dir,
			Configuration: map[string]interface{}{"mode_flag": "--mode"},
			Environments:  &adapter.ProgramEnvironments{Runtime: realRuntimeEnv(256)},
		}
	}

	// —— 第一段：默认只读 → 必须给出可操作的 EROFS 提示 ——
	a := New()
	ctx := newCtx()
	res, err := a.Start(ctx)
	if err != nil {
		t.Fatalf("Start 返回 error: %v", err)
	}
	if res.Status == adapter.StatusSuccess {
		_, _ = a.Stop(ctx)
		t.Fatalf("需要写 work_dir 的程序在只读挂载下竟然启动成功：只读挂载没生效")
	}
	t.Logf("只读挂载下 Start 错误体原文:\n%s", res.Error)
	for _, want := range []string{"只读方式挂载 work_dir", "RSI_SERVE_MOUNT_RW=1"} {
		if !strings.Contains(res.Error, want) {
			t.Errorf("错误体缺少 %q\n实际: %s", want, res.Error)
		}
	}

	// —— 第二段：RSI_SERVE_MOUNT_RW=1 → 挂载必须真的 rw ——
	t.Setenv("RSI_SERVE_MOUNT_RW", "1")
	a2 := New()
	ctx2 := newCtx()
	var name string
	started := false
	t.Cleanup(func() {
		if started {
			_, _ = a2.Stop(ctx2)
		}
		if name != "" {
			_ = exec.Command("docker", "rm", "-f", name).Run()
		}
	})
	res2, err2 := a2.Start(ctx2)
	if err2 != nil {
		t.Fatalf("Start 返回 error: %v", err2)
	}
	if res2.Status != adapter.StatusSuccess {
		t.Fatalf("RSI_SERVE_MOUNT_RW=1 时仍启动失败: %s", res2.Error)
	}
	started = true
	name = dataString(res2.Data, "container_name")
	if ro, ok := res2.Data["mount_readonly"].(bool); ok && ro {
		t.Errorf("RSI_SERVE_MOUNT_RW=1 时 Data[mount_readonly] 仍为 true")
	}

	mounts := containerMounts(t, name)
	rw := false
	for _, m := range mounts {
		if dest, _ := m["Destination"].(string); dest == realContainerWorkDir {
			rw, _ = m["RW"].(bool)
			t.Logf("work_dir 挂载（docker inspect 原文）: %v", m)
		}
	}
	if !rw {
		t.Fatalf("RSI_SERVE_MOUNT_RW=1 时 %s 的挂载不是 rw: %+v", realContainerWorkDir, mounts)
	}
	code, body, herr := httpGetReal("http://"+dataString(res2.Data, "endpoint")+"/healthz", 10*time.Second)
	if herr != nil || code != http.StatusOK {
		t.Fatalf("rw 模式下服务不可访问: code=%d err=%v body=%s", code, herr, body)
	}
}
