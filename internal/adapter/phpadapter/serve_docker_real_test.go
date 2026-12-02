package phpadapter

import (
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

// 本文件是 T5-4 的 V2：php-demo + `php -S` builtin 的**真机**验证。
//
// 目的：证明容器 serve 不是「js 特例」——PHP 走的是完全不同的容器内命令
// （`php -S 0.0.0.0:<port> -t ./`，docroot 与监听地址都由适配器换算成容器内相对路径），
// 但同样要满足「宿主能访问 + 业务结果正确 + 停掉无残留」。
//
// 门禁与 js 一致：只有 RSI_REAL_DOCKER=1 才跑。
//
//	RSI_REAL_DOCKER=1 CGO_ENABLED=0 go test ./internal/adapter/phpadapter/ -run TestRealDocker -v -timeout 10m

const (
	// realDockerGateEnv 是真机验证总开关。
	realDockerGateEnv = "RSI_REAL_DOCKER"
	// realPHPImage 是本机已存在的 php 镜像（官方 image 的 apache 变体同样带 CLI，
	// `php -S` 可用；避免真机测试触发拉取）。
	realPHPImage = "php:7.0.0-apache"
	// realContainerWorkDir 是容器内工作目录（与执行层缺省值一致）。
	realContainerWorkDir = "/rsi/work"
)

// requireRealDocker 在「不允许真机验证」时跳过测试，并确认 docker / 镜像可用。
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

// dockerOutput 执行一条 docker 命令并返回输出（失败只记日志，由调用方断言输出内容）。
func dockerOutput(t *testing.T, args ...string) string {
	t.Helper()
	out, err := exec.Command("docker", args...).CombinedOutput()
	if err != nil {
		t.Logf("docker %s 非零退出（输出仍可用）: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

// repoPath 返回仓库内相对路径的绝对形式（package 目录是 internal/adapter/phpadapter）。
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

// realRuntimeEnv 构造真机 docker 运行环境。
func realRuntimeEnv(memLimitMB int) *adapter.Environment {
	return &adapter.Environment{
		Kind:       adapter.EnvDocker,
		Image:      realPHPImage,
		WorkDir:    realContainerWorkDir,
		CPULimit:   2,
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

// phpWorkloadResult 是 php-demo GET / 的响应体（只取断言用到的字段）。
type phpWorkloadResult struct {
	Status      string `json:"status"`
	Checksum    string `json:"checksum"`
	Correctness bool   `json:"correctness"`
}

// decodePHPWorkload 解析 php-demo 的负载结果 JSON。
func decodePHPWorkload(t *testing.T, body string) phpWorkloadResult {
	t.Helper()
	var res phpWorkloadResult
	if err := json.Unmarshal([]byte(strings.TrimSpace(body)), &res); err != nil {
		t.Fatalf("解析负载结果 JSON 失败: %v\n原文: %s", err, body)
	}
	return res
}

// TestRealDockerPHPBuiltinServe 是 V2 主场景：php-demo + `php -S`（builtin）。
//
// 断言：Start 成功 → GET / 返回 php-demo 的 JSON 且 correctness=true
// → 两次 checksum 相同 → Stop 后容器消失。
//
// 这条断言真的抓到过一个缺陷：php-demo 原先只按 CLI SAPI 写（`STDOUT` 常量与 `$argv`
// 在 cli-server 下不存在），`php -S` 下每个请求都返回 HTTP 200 + Fatal error 文本。
// 只探状态码的探活完全察觉不到，只有「两次 checksum 一致 + correctness」能抓到。
func TestRealDockerPHPBuiltinServe(t *testing.T) {
	requireRealDocker(t, realPHPImage)

	dir := repoPath(t, filepath.Join("examples", "php-demo"))
	a := New()
	ctx := &adapter.Context{
		ProgramID: "php-demo",
		TaskID:    "verify-t2",
		WorkDir:   dir,
		Configuration: map[string]interface{}{
			"serve_mode":  "builtin",
			"listen_port": 8080,
			"entry":       "index.php",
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
	hostPort := dataInt(res.Data, "host_port")
	endpoint := dataString(res.Data, "endpoint")
	t.Logf("容器已启动: name=%s endpoint=%s data=%+v", name, endpoint, res.Data)

	if name == "" || dataString(res.Data, "container_id") == "" {
		t.Errorf("Data 缺少 container_name / container_id: %+v", res.Data)
	}
	if hostPort <= 0 || endpoint == "" {
		t.Fatalf("宿主端口未发布：host_port=%d endpoint=%q", hostPort, endpoint)
	}
	if res.ProcessID != 0 {
		t.Errorf("容器模式 Result.ProcessID 必须为 0，实际 %d", res.ProcessID)
	}
	// 容器内命令必须是 0.0.0.0 的 php -S，且工作目录相对表达（无宿主绝对路径）。
	command := dataString(res.Data, "command")
	t.Logf("容器内命令: %s", command)
	if !strings.Contains(command, "-S 0.0.0.0:8080") {
		t.Errorf("容器内命令未绑 0.0.0.0:8080（绑 127.0.0.1 时宿主会拿到 empty reply）: %s", command)
	}
	if strings.Contains(command, dir) {
		t.Errorf("容器内命令含宿主绝对路径 %s（容器里不存在）: %s", dir, command)
	}

	running := strings.TrimSpace(dockerOutput(t, "inspect", "-f", "{{.State.Running}}", name))
	if running != "true" {
		t.Fatalf("docker inspect State.Running=%q（期望 true）", running)
	}
	health, herr := a.HealthCheck(ctx)
	if herr != nil {
		t.Fatalf("HealthCheck 返回 error: %v", herr)
	}
	if health.Health != adapter.HealthHealthy {
		t.Fatalf("HealthCheck=%s（期望 HEALTHY），detail=%v", health.Health, health.Data["health_detail"])
	}
	t.Logf("HealthCheck=%s detail=%v", health.Health, health.Data["health_detail"])

	// —— 业务正确性：两次 GET / 必须给出同一个 checksum 且 correctness=true ——
	code, body, gerr := httpGetReal("http://"+endpoint+"/", 120*time.Second)
	if gerr != nil {
		t.Fatalf("第一次 GET / 失败: %v", gerr)
	}
	if code != http.StatusOK {
		t.Fatalf("第一次 GET / 状态码 %d，body=%s", code, body)
	}
	t.Logf("GET / #1 → %s", strings.TrimSpace(body))
	first := decodePHPWorkload(t, body)

	code2, body2, gerr2 := httpGetReal("http://"+endpoint+"/", 120*time.Second)
	if gerr2 != nil {
		t.Fatalf("第二次 GET / 失败: %v", gerr2)
	}
	if code2 != http.StatusOK {
		t.Fatalf("第二次 GET / 状态码 %d，body=%s", code2, body2)
	}
	t.Logf("GET / #2 → %s", strings.TrimSpace(body2))
	second := decodePHPWorkload(t, body2)

	if !first.Correctness || !second.Correctness {
		t.Fatalf("correctness 必须为 true：first=%v second=%v", first.Correctness, second.Correctness)
	}
	if first.Checksum == "" || first.Checksum != second.Checksum {
		t.Fatalf("两次 checksum 不一致（%q vs %q）：服务可能在产出假数据", first.Checksum, second.Checksum)
	}
	if logs := dockerOutput(t, "logs", "--tail", "20", name); strings.TrimSpace(logs) != "" {
		t.Logf("docker logs --tail 20 %s:\n%s", name, strings.TrimSpace(logs))
	}

	// —— Stop 后无残留 ——
	if _, err := a.Stop(ctx); err != nil {
		t.Fatalf("Stop 返回 error: %v", err)
	}
	started = false
	leftover := strings.TrimSpace(dockerOutput(t, "ps", "-a", "--filter", "name="+name, "--format", "{{.Names}}"))
	if leftover != "" {
		t.Fatalf("Stop 之后容器仍残留: %s", leftover)
	}
	t.Logf("Stop 后 `docker ps -a --filter name=%s` 为空（无残留），host_port=%s", name, strconv.Itoa(hostPort))
}
