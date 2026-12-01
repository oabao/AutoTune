// Package pyadapter 实现 Python 程序的源码优化（L3，多语言引擎复用示例）。
//
// 通过 sourceutil.PythonLang（缩进式函数体）+ cProfile 热点定位 + py_compile 语法检查
// + 运行结果正确性校验，验证「多语言源码优化」能力与 Go 共享同一套公共引擎。
package pyadapter

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/sourceutil"
)

// Adapter 是 Python 源码优化适配器。
type Adapter struct{}

// New 创建 Python 适配器。
func New() *Adapter { return &Adapter{} }

func sourcePath(ctx *adapter.Context) (string, error) {
	if ctx == nil || strings.TrimSpace(ctx.WorkDir) == "" {
		return "", fmt.Errorf("源码优化需要 work_dir")
	}
	return filepath.Join(ctx.WorkDir, "examples", "py-demo", "sum.py"), nil
}

func pythonBin() string {
	if p := os.Getenv("RSI_PYTHON_BIN"); p != "" {
		return p
	}
	return "python3"
}

// ParseSource 解析 Python 源码结构（复用 sourceutil.PythonLang 提取函数）。
func (a *Adapter) ParseSource(ctx *adapter.Context) (*adapter.Result, error) {
	path, err := sourcePath(ctx)
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return adapter.NewFailedResult("读取源码失败: " + err.Error()), nil
	}
	src := string(b)
	model := sourceutil.ParseModel(src, sourceutil.PythonLang, ctx.ProgramID, "examples/py-demo/sum.py")
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Data: map[string]interface{}{
			"file":      "examples/py-demo/sum.py",
			"source":    src,
			"functions": sourceutil.ListFunctions(src, sourceutil.PythonLang),
			"model":     model,
		},
	}, nil
}

// AnalyzeSource 分析源码（复用 ParseSource）。
func (a *Adapter) AnalyzeSource(ctx *adapter.Context) (*adapter.Result, error) {
	return a.ParseSource(ctx)
}

// LocateHotspots 用 cProfile 定位真实热点函数（回退：函数名启发式）。
func (a *Adapter) LocateHotspots(ctx *adapter.Context) (*adapter.Result, error) {
	if res, err := a.CollectProfile(ctx); err == nil && res.Status == adapter.StatusSuccess {
		if hs, ok := res.Data["hotspots"].([]string); ok && len(hs) > 0 {
			return &adapter.Result{Status: adapter.StatusSuccess, Data: map[string]interface{}{"hotspots": hs}}, nil
		}
	}
	r, _ := a.ParseSource(ctx)
	funcs, _ := r.Data["functions"].([]string)
	var hotspots []string
	for _, f := range funcs {
		if strings.Contains(f, "sum") || strings.Contains(f, "parallel") || strings.Contains(f, "main") {
			hotspots = append(hotspots, f)
		}
	}
	return &adapter.Result{Status: adapter.StatusSuccess, Data: map[string]interface{}{"hotspots": hotspots}}, nil
}

// CollectProfile 用 cProfile 采集热点函数（D03 §10.4）。
func (a *Adapter) CollectProfile(ctx *adapter.Context) (*adapter.Result, error) {
	path, err := sourcePath(ctx)
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	// cProfile 采集：带超时，避免采集进程 hang（toolTimeout = 120s）。
	out, err := runTool("", nil, pythonBin(), "-m", "cProfile", "-s", "tottime", path, "--size", "5000000")
	if err != nil {
		return adapter.NewFailedResult("cProfile 采集失败: " + err.Error()), nil
	}
	hotspots := parseCProfile(string(out), "sum.py")
	if len(hotspots) == 0 {
		return adapter.NewFailedResult("未解析到热点函数"), nil
	}
	return &adapter.Result{Status: adapter.StatusSuccess, Data: map[string]interface{}{"hotspots": hotspots}}, nil
}

// parseCProfile 从 `python -m cProfile -s tottime` 文本输出提取目标文件的热点函数名。
// targetFile 用于只保留目标程序自身的函数（过滤标准库/argparse/importlib 等）。
func parseCProfile(out, targetFile string) []string {
	var hotspots []string
	seen := make(map[string]bool)
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, "ncalls") || strings.Contains(line, "function calls") {
			continue // 跳过表头/汇总行
		}
		// 末字段形如 "filename:lineno(function)"
		fields := strings.Fields(line)
		if len(fields) < 6 {
			continue
		}
		last := fields[len(fields)-1]
		// 只保留目标文件的函数（排除标准库）。
		if !strings.Contains(last, targetFile+":") {
			continue
		}
		lo := strings.LastIndex(last, "(")
		hi := strings.LastIndex(last, ")")
		if lo < 0 || hi < 0 || hi < lo {
			continue
		}
		name := last[lo+1 : hi]
		if strings.Contains(name, "<") || name == "" || strings.HasPrefix(name, "_") {
			continue
		}
		if !seen[name] {
			seen[name] = true
			hotspots = append(hotspots, name)
		}
	}
	return hotspots
}

// ApplyPatch 应用函数级 Patch（复用 sourceutil.PythonLang 缩进式替换）。
func (a *Adapter) ApplyPatch(ctx *adapter.Context, patch map[string]interface{}) (*adapter.Result, error) {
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
		replaced, err := sourceutil.ReplaceFunction(src, fn, code, sourceutil.PythonLang)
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

// Build Python 无编译，做语法检查（py_compile）。
func (a *Adapter) Build(ctx *adapter.Context) (*adapter.Result, error) {
	path, err := sourcePath(ctx)
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	start := time.Now()
	// 语法检查：带超时，避免 py_compile hang（toolTimeout = 120s）。
	out, berr := runTool("", nil, pythonBin(), "-m", "py_compile", path)
	if berr != nil {
		return adapter.NewFailedResult("语法检查失败: " + berr.Error() + "\n" + strings.TrimSpace(string(out))), nil
	}
	// 静态检查（用户声明命令优先，如 ruff/pylint，D03 §6.2 Step 5）。
	scCmd := ""
	if ctx != nil && ctx.Build != nil {
		scCmd = ctx.Build.StaticCheckCmd
	}
	staticCheck := adapter.RunStaticCheck(adapter.ContractWorkDir(ctx), scCmd)
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Data: map[string]interface{}{
			"build": adapter.BuildResult{
				Status:      adapter.StatusSuccess,
				Log:         strings.TrimSpace(string(out)),
				DurationMs:  time.Since(start).Milliseconds(),
				StaticCheck: staticCheck,
			},
		},
	}, nil
}

// RunTests 运行程序校验业务正确性（sum == expected）。
func (a *Adapter) RunTests(ctx *adapter.Context) (*adapter.Result, error) {
	if checks := ctx.CorrectnessChecks(); len(checks) > 0 {
		return adapter.RunCorrectnessContract(adapter.ContractWorkDir(ctx), checks), nil
	}
	r, err := runPyDemo(ctx, "--mode=once")
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	if !r.Correctness {
		return adapter.NewFailedResult("正确性校验失败"), nil
	}
	return &adapter.Result{Status: adapter.StatusSuccess, Data: map[string]interface{}{"passed": true}}, nil
}
