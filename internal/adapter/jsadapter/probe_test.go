package jsadapter

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// 本文件直接对探针模块（probe/rsi_probe.cjs）做契约测试，不经过适配器。
//
// 为什么要测到这一层：探针是「唯一会碰被测进程」的东西，它的三条纪律一旦破，
// 上层所有取证结果都会变成假的，而假数据比没有数据更危险：
//   1. 默认不得把自己注入到子线程（否则 worker 启动被抬高，测出来的数是探针的功劳）；
//   2. 显式开启时必须能注入（否则「线程内部画像」这一节永远是空的）；
//   3. 绝不能改变被测程序的退出码与输出（否则平台的正确性门禁会误判）。

// writeProbe 把内嵌探针写到临时目录，返回其路径。
func writeProbe(t *testing.T) string {
	t.Helper()
	path, err := installProbe(t.TempDir())
	if err != nil {
		t.Fatalf("安装探针失败: %v", err)
	}
	return path
}

// execArgvProgram 让一个 worker 把自己进程内的 execArgv 报回来。
//
// 这是「探针有没有泄漏进子线程」的唯一可靠观测点：worker 内部看不到父进程的
// 命令行，只能靠它自己报 process.execArgv。
const execArgvProgram = `'use strict';
const { Worker } = require('worker_threads');
const CODE = 'const {parentPort} = require("worker_threads");'
  + 'let s = 0; for (let i = 0; i < 2000; i += 1) { s += i; }'
  + 'parentPort.postMessage({ sum: s, execArgv: process.execArgv });';
const w = new Worker(CODE, { eval: true });
w.once('message', (m) => {
  console.log(JSON.stringify({
    status: 'ok', correctness: true, checksum: 'c' + m.sum,
    latency_ms: 1, cpu_seconds: 0, throughput: 1, memory_bytes: 1,
    workerExecArgv: m.execArgv,
  }));
});
`

// TestProbeDoesNotLeakIntoWorkerByDefault 证明默认模式下探针不会进入子线程。
//
// 这是「没改被测程序、也没改变它的运行条件」的硬证据：同一份程序在装了探针与
// 没装探针时，worker 里看到的 execArgv 必须完全一致。
func TestProbeDoesNotLeakIntoWorkerByDefault(t *testing.T) {
	requireNode(t)
	dir := t.TempDir()
	script := filepath.Join(dir, "index.js")
	if err := os.WriteFile(script, []byte(execArgvProgram), 0o644); err != nil {
		t.Fatalf("写入程序失败: %v", err)
	}
	probe := writeProbe(t)
	out := filepath.Join(dir, "runtime.json")

	cmd := exec.Command(nodeBin(), "--require", probe, script)
	cmd.Env = append(os.Environ(), "RSI_PROBE_OUT="+out)
	raw, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("运行失败: %v\n%s", err, raw)
	}
	var got struct {
		WorkerExecArgv []string `json:"workerExecArgv"`
	}
	if jerr := json.Unmarshal(lastJSONLine(raw), &got); jerr != nil {
		t.Fatalf("解析输出失败: %v\n%s", jerr, raw)
	}
	for _, arg := range got.WorkerExecArgv {
		if strings.Contains(arg, probeFileName) {
			t.Fatalf("默认模式下探针泄漏进了子线程（真正的启动开销会被观测行为放大）: %v", got.WorkerExecArgv)
		}
	}
	// 证据本身仍然必须产出（只是不采线程内部画像）。
	if _, serr := os.Stat(out); serr != nil {
		t.Fatalf("主线程证据未落盘: %v", serr)
	}
}

// TestProbeInjectsIntoWorkerWhenEnabled 是上一个用例的正向对照：
// 显式开启后探针必须真的进入子线程，否则「worker 内部画像」无从谈起。
func TestProbeInjectsIntoWorkerWhenEnabled(t *testing.T) {
	requireNode(t)
	dir := t.TempDir()
	script := filepath.Join(dir, "index.js")
	if err := os.WriteFile(script, []byte(execArgvProgram), 0o644); err != nil {
		t.Fatalf("写入程序失败: %v", err)
	}
	probe := writeProbe(t)
	out := filepath.Join(dir, "runtime.json")

	cmd := exec.Command(nodeBin(), "--require", probe, script)
	cmd.Env = append(os.Environ(), "RSI_PROBE_OUT="+out, "RSI_PROBE_WORKER_PROFILE=1")
	raw, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("运行失败: %v\n%s", err, raw)
	}
	var got struct {
		WorkerExecArgv []string `json:"workerExecArgv"`
	}
	if jerr := json.Unmarshal(lastJSONLine(raw), &got); jerr != nil {
		t.Fatalf("解析输出失败: %v\n%s", jerr, raw)
	}
	found := false
	for _, arg := range got.WorkerExecArgv {
		if strings.Contains(arg, probeFileName) {
			found = true
		}
	}
	if !found {
		t.Fatalf("开启 RSI_PROBE_WORKER_PROFILE 后探针应注入子线程，实际 execArgv=%v", got.WorkerExecArgv)
	}
	// 每个 worker 都应产出一份内部画像。
	matches, _ := filepath.Glob(out + ".*." + "worker.json")
	if len(matches) == 0 {
		t.Fatalf("开启注入后应产出 worker 内部画像，实际没有")
	}
}

// TestProbeKeepsExitCodeAndStillWritesEvidence 证明探针不会污染被测程序的行为：
// 退出码原样保留，且崩溃场景下证据照样落盘（否则失败样本无法诊断）。
func TestProbeKeepsExitCodeAndStillWritesEvidence(t *testing.T) {
	requireNode(t)
	dir := t.TempDir()
	script := filepath.Join(dir, "boom.js")
	if err := os.WriteFile(script, []byte("process.stderr.write('fatal: boom\\n');\nprocess.exit(3);\n"), 0o644); err != nil {
		t.Fatalf("写入程序失败: %v", err)
	}
	probe := writeProbe(t)
	out := filepath.Join(dir, "runtime.json")

	cmd := exec.Command(nodeBin(), "--require", probe, script)
	cmd.Env = append(os.Environ(), "RSI_PROBE_OUT="+out)
	err := cmd.Run()
	code := 0
	if exitErr, ok := err.(*exec.ExitError); ok {
		code = exitErr.ExitCode()
	} else if err != nil {
		t.Fatalf("运行失败: %v", err)
	}
	if code != 3 {
		t.Fatalf("探针不得改变退出码：期望 3，实际 %d", code)
	}
	data, rerr := os.ReadFile(out)
	if rerr != nil {
		t.Fatalf("崩溃场景下证据也应落盘: %v", rerr)
	}
	var report map[string]interface{}
	if jerr := json.Unmarshal(data, &report); jerr != nil {
		t.Fatalf("证据不是合法 JSON: %v", jerr)
	}
	if report["schema"] != "rsi.js-runtime-evidence/1" {
		t.Fatalf("证据 schema 不符: %v", report["schema"])
	}
}

// lastJSONLine 取输出里最后一个能解析成 JSON 对象的片段。
//
// 探针只在失败时写 stderr 日志，但「只在成功时不写」这种假设不该由测试来赌：
// 目标程序自身也可能往 stdout 打日志，取最后一段合法 JSON 是最稳的读法。
func lastJSONLine(raw []byte) []byte {
	frag, ok := extractJSONObject(raw)
	if !ok {
		return raw
	}
	return frag
}
