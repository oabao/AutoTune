package goadapter

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/sourceutil"
)

// toolTimeout 是构建/分析类外部工具的默认超时（编译、pprof、vet 等）。
// 防止工具链 hang（如 go build 阻塞在网络/编译死循环）导致永久阻塞。
const toolTimeout = 120 * time.Second

// runTool 带超时执行外部工具并返回合并输出（替代裸 exec.Command，避免永久阻塞）。
// 超时后 ctx 取消会终止子进程；返回 err 包含超时原因。
func runTool(dir string, env []string, name string, args ...string) ([]byte, error) {
	cctx, cancel := context.WithTimeout(context.Background(), toolTimeout)
	defer cancel()
	cmd := exec.CommandContext(cctx, name, args...)
	if dir != "" {
		cmd.Dir = dir
	}
	if env != nil {
		cmd.Env = env
	}
	out, err := cmd.CombinedOutput()
	if cctx.Err() == context.DeadlineExceeded {
		return out, fmt.Errorf("工具 %s 执行超时（%s）", name, toolTimeout)
	}
	return out, err
}

// 本文件实现 SourceOptimizationAdapter（D03 §3.2，L3 源码优化能力）。
// Go 的 L3 能力针对 examples/go-demo 源码：解析、热点定位、函数级 Patch、构建、测试。
// 语言无关的公共逻辑（括号匹配/函数替换/热点解析）复用 sourceutil，实现多语言引擎共享。

// sourcePath 返回 go-demo 源码文件路径（相对 ctx.WorkDir，即项目根）。
func sourcePath(ctx *adapter.Context) (string, error) {
	if ctx == nil || strings.TrimSpace(ctx.WorkDir) == "" {
		return "", fmt.Errorf("源码优化需要 work_dir（源码目录）")
	}
	return filepath.Join(ctx.WorkDir, "examples", "go-demo", "main.go"), nil
}

// goBin 定位 Go 工具链（优先环境变量，其次本地 toolchain，最后系统 go）。
func goBin() string {
	if p := os.Getenv("RSI_GO_BIN"); p != "" {
		return p
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		cand := filepath.Join(home, "rsi-toolchain/go/bin/go")
		if _, err := os.Stat(cand); err == nil {
			return cand
		}
	}
	return "go"
}

// ParseSource 解析源码结构，返回完整源码与函数列表（D03 §3.2）。
func (g *GoAdapter) ParseSource(ctx *adapter.Context) (*adapter.Result, error) {
	path, err := sourcePath(ctx)
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return adapter.NewFailedResult("读取源码失败: " + err.Error()), nil
	}
	src := string(b)
	model := sourceutil.ParseModel(src, sourceutil.GoLang, ctx.ProgramID, "examples/go-demo/main.go")
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Data: map[string]interface{}{
			"file":      "examples/go-demo/main.go",
			"source":    src,
			"functions": sourceutil.ListFunctions(src, sourceutil.GoLang),
			"model":     model,
			"lines":     len(strings.Split(src, "\n")),
		},
	}, nil
}

// AnalyzeSource 分析源码（MVP：返回函数列表与行数统计）。
func (g *GoAdapter) AnalyzeSource(ctx *adapter.Context) (*adapter.Result, error) {
	r, err := g.ParseSource(ctx)
	if err != nil || r.Status != adapter.StatusSuccess {
		return r, err
	}
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Data: map[string]interface{}{
			"functions": r.Data["functions"],
			"lines":     r.Data["lines"],
		},
	}, nil
}

// LocateHotspots 定位候选热点函数（D03 §10.4：优先 Profile 驱动，回退命名启发式）。
func (g *GoAdapter) LocateHotspots(ctx *adapter.Context) (*adapter.Result, error) {
	// 优先：真实 CPU Profile 驱动热点定位。
	if res, err := g.CollectProfile(ctx); err == nil && res.Status == adapter.StatusSuccess {
		if hs, ok := res.Data["hotspots"].([]string); ok && len(hs) > 0 {
			return &adapter.Result{
				Status: adapter.StatusSuccess,
				Data:   map[string]interface{}{"hotspots": hs},
			}, nil
		}
	}
	// 回退：命名启发式（Profile 不可用时）。
	r, err := g.ParseSource(ctx)
	if err != nil || r.Status != adapter.StatusSuccess {
		return r, err
	}
	funcs, _ := r.Data["functions"].([]string)
	var hotspots []string
	for _, f := range funcs {
		if strings.Contains(f, "parallel") || strings.Contains(f, "Sum") ||
			strings.Contains(f, "run") || strings.Contains(f, "Bench") {
			hotspots = append(hotspots, f)
		}
	}
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Data:   map[string]interface{}{"hotspots": hotspots},
	}, nil
}

// CollectProfile 采集目标程序的 CPU Profile，并解析出热点函数（D03 §10.4）。
func (g *GoAdapter) CollectProfile(ctx *adapter.Context) (*adapter.Result, error) {
	tmp, err := os.CreateTemp("", "rsi-cpu-*.prof")
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	profilePath := tmp.Name()
	_ = tmp.Close()
	defer os.Remove(profilePath)

	// 运行目标程序 benchmark 并采集 CPU profile（带超时，防止目标程序 hang）。
	cmdEnv := envOf(ctx)
	cmdDir := ""
	if ctx != nil && strings.TrimSpace(ctx.WorkDir) != "" {
		cmdDir = ctx.WorkDir
	}
	if out, err := runTool(cmdDir, cmdEnv, commandOf(ctx), "-profile="+profilePath, "-mode=bench"); err != nil {
		return adapter.NewFailedResult("profile 采集失败: " + err.Error() + "\n" + strings.TrimSpace(string(out))), nil
	}

	// 用 go tool pprof 解析 top 热点函数（带超时）。
	topOut, err := runTool("", nil, goBin(), "tool", "pprof", "-top", "-nodecount=10", profilePath)
	if err != nil {
		return adapter.NewFailedResult("profile 解析失败: " + err.Error()), nil
	}

	hotspots := sourceutil.ParsePprofTop(string(topOut), "main.")
	if len(hotspots) == 0 {
		return adapter.NewFailedResult("未从 profile 解析到热点函数"), nil
	}
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Data: map[string]interface{}{
			"hotspots": hotspots,
		},
	}, nil
}

// ApplyPatch 应用源码 Patch（D03 §3.3 结构化）。
//
// 支持两种 patch：
//   - {"function": "<函数名>", "code": "<完整新函数定义>"}  函数级替换
//   - {"content": "<整个新文件内容>"}                       文件级覆盖
func (g *GoAdapter) ApplyPatch(ctx *adapter.Context, patch map[string]interface{}) (*adapter.Result, error) {
	path, err := sourcePath(ctx)
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return adapter.NewFailedResult("读取源码失败: " + err.Error()), nil
	}
	src := string(b)

	newSrc := src
	if content, ok := patch["content"].(string); ok && strings.TrimSpace(content) != "" {
		newSrc = content
	} else {
		fn, _ := patch["function"].(string)
		code, _ := patch["code"].(string)
		if fn == "" || strings.TrimSpace(code) == "" {
			return adapter.NewFailedResult("patch 需含 function+code 或 content"), nil
		}
		replaced, err := sourceutil.ReplaceFunction(src, fn, code, sourceutil.GoLang)
		if err != nil {
			return adapter.NewFailedResult(err.Error()), nil
		}
		newSrc = replaced
	}

	if err := os.WriteFile(path, []byte(newSrc), 0o644); err != nil {
		return adapter.NewFailedResult("写回源码失败: " + err.Error()), nil
	}
	return adapter.NewSuccessResult(), nil
}

// Build 编译目标程序到临时二进制，并更新 ctx.Configuration["command"] 指向新产物。
func (g *GoAdapter) Build(ctx *adapter.Context) (*adapter.Result, error) {
	if ctx == nil || strings.TrimSpace(ctx.WorkDir) == "" {
		return adapter.NewFailedResult("构建需要 work_dir"), nil
	}
	dir, err := os.MkdirTemp("", "rsi-go-src-")
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	bin := filepath.Join(dir, "go-demo")
	start := time.Now()
	out, berr := runTool(ctx.WorkDir, append(os.Environ(), "CGO_ENABLED=0", "GOTOOLCHAIN=local", "GOPROXY=https://goproxy.cn,direct"), goBin(), "build", "-o", bin, "./examples/go-demo")
	if berr != nil {
		return adapter.NewFailedResult(fmt.Sprintf("编译失败: %v\n%s", berr, strings.TrimSpace(string(out)))), nil
	}
	if ctx.Configuration == nil {
		ctx.Configuration = make(map[string]interface{})
	}
	ctx.Configuration[cfgKeyCommand] = bin
	// 静态检查（go vet，D03 §6.2 Step 5；用户声明命令优先）。
	scCmd := "go vet ./examples/go-demo"
	if ctx.Build != nil && strings.TrimSpace(ctx.Build.StaticCheckCmd) != "" {
		scCmd = ctx.Build.StaticCheckCmd
	}
	vetOut, _ := runTool(ctx.WorkDir, append(os.Environ(), "CGO_ENABLED=0", "GOTOOLCHAIN=local"), "sh", "-c", scCmd)
	staticCheck := strings.TrimSpace(string(vetOut))
	// 结构化构建产物（D03 §6.2 Step 4）：制品路径 + 哈希 + 时长 + 日志 + 静态检查。
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Data: map[string]interface{}{
			"build": adapter.BuildResult{
				Status:      adapter.StatusSuccess,
				Log:         strings.TrimSpace(string(out)),
				DurationMs:  time.Since(start).Milliseconds(),
				Artifacts:   []adapter.BuildArtifact{adapter.ComputeArtifact(bin)},
				StaticCheck: staticCheck,
			},
		},
	}, nil
}

// RunTests 运行正确性验证（优先用户契约的多检查项，D06 §4.6；回退跑单次负载校验 checksum 与 correctness）。
func (g *GoAdapter) RunTests(ctx *adapter.Context) (*adapter.Result, error) {
	if checks := ctx.CorrectnessChecks(); len(checks) > 0 {
		return adapter.RunCorrectnessContract(adapter.ContractWorkDir(ctx), checks), nil
	}
	r, err := g.runTarget(ctx, "-mode=once")
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	if !r.Correctness {
		return adapter.NewFailedResult("源码修改后正确性校验失败"), nil
	}
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Data: map[string]interface{}{
			"passed": true, "checksum": r.Checksum, "output_hash": r.Checksum,
		},
	}, nil
}
