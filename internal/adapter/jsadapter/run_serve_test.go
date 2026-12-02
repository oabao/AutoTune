package jsadapter

import (
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
)

// TestServeArgvCarriesModeFlag 守住 D-1 回归：serve 模式的 argv 必须带上
// `--mode=serve`。缺失时 js-demo 只认 mode === 'serve' 才启动 HTTP 监听，
// 会静默退化为 once（跑完一轮负载立刻退出），容器化后表现为「容器 1 秒内 Exited(0)」。
//
// 端口来源的结论（T5-3）：jsadapter 的参数清单（manifest.go）里没有声明 port /
// listen_port 之类的端口参数，设计文档也规定「JS 的 serve 端口由适配器代码声明为
// 固定 8080（ServeEndpoint 常量）」，因此 programs.go 里 js-demo 的 ContextConfig
// 不新增端口参数——js-demo 自身默认监听 8080，与 ServeEndpoint 常量天然一致。
// 若 T5-2 需要显式传端口，走已声明的 run_args（`--port=8080`），本测试覆盖该路径。
func TestServeArgvCarriesModeFlag(t *testing.T) {
	dir := newTempProject(t, map[string]string{
		"package.json": `{"name":"demo","version":"1.0.0","main":"index.js"}`,
		"index.js":     "console.log('hi');",
	})

	// 1) 与 programs.go 里 js-demo 的默认配置一致：只声明 mode_flag。
	//    argv 必须含 --mode=serve，且不应出现 once/bench 模式。
	ctx := &adapter.Context{
		WorkDir:       dir,
		Configuration: map[string]interface{}{paramModeFlag: "--mode"},
	}
	spec, err := New().newRunSpec(ctx, runModeServe)
	if err != nil {
		t.Fatalf("newRunSpec(serve) 失败: %v", err)
	}
	cmd := spec.command()
	t.Logf("serve argv（programs.go 默认配置：仅 mode_flag） = %s", cmd)
	if !strings.Contains(cmd, "--mode=serve") {
		t.Errorf("serve 模式 argv 缺少 --mode=serve: %s", cmd)
	}
	for _, unwanted := range []string{"--mode=once", "--mode=bench"} {
		if strings.Contains(cmd, unwanted) {
			t.Errorf("serve 模式 argv 不应含 %s: %s", unwanted, cmd)
		}
	}
	if !strings.Contains(cmd, "index.js") {
		t.Errorf("argv 缺少入口文件: %s", cmd)
	}
	// --mode=serve 必须位于入口文件之后（它是目标程序自己的参数，不是 node 的执行参数）。
	if strings.Index(cmd, "--mode=serve") < strings.Index(cmd, "index.js") {
		t.Errorf("--mode=serve 必须位于入口文件之后: %s", cmd)
	}
	// 未声明端口参数时不得自行追加 --port（demo 默认 8080，重复传只是噪声）。
	if strings.Contains(cmd, "--port") {
		t.Errorf("未声明端口参数时不应追加 --port（demo 默认 8080）: %s", cmd)
	}

	// 2) 显式声明 run_args 端口时，端口参数与模式参数必须同时出现。
	ctxPort := &adapter.Context{
		WorkDir: dir,
		Configuration: map[string]interface{}{
			paramModeFlag: "--mode",
			paramRunArgs:  "--port=8080",
		},
	}
	specPort, err := New().newRunSpec(ctxPort, runModeServe)
	if err != nil {
		t.Fatalf("newRunSpec(serve + run_args) 失败: %v", err)
	}
	cmdPort := specPort.command()
	t.Logf("serve argv（显式 run_args 端口） = %s", cmdPort)
	for _, want := range []string{"--mode=serve", "--port=8080", "index.js"} {
		if !strings.Contains(cmdPort, want) {
			t.Errorf("serve 模式 argv 缺少 %q: %s", want, cmdPort)
		}
	}
}
