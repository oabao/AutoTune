package main

// MN16：CLI 参数解析与退出码契约（docs/governance/p7b-design.md §4 Q4 / §7）。
//
// ★ 必须测**构建后的二进制**，不能测 `go run`：
//
//	$ go run ./cmd/corehygiene --nope ; echo $?   → 1   （程序内部 exit 2）
//	$ /tmp/corehygiene --nope ; echo $?           → 2   （直接跑二进制）
//
// `go run` 把任何非 0 退出码塌陷成 1。用 go run 测，要么误以为 exit 2 已实现，要么误以为
// 它没实现 —— 两种结论都是错的。所以本文件在 TestMain 里 `go build` 一次，之后逐条跑二进制。
//
// 覆盖的情况（缺一条就是一个已知的假通过入口）：
//
//	① `--by-file` 单独传      ⇒ root=".", exit 0
//	② 未知参数 `--nope`        ⇒ exit 2
//	③ 位置参数 `./somedir`     ⇒ exit 2（Go 的 flag 包**不会**替你拦，必须自己判）
//	④ `--root /nonexistent`   ⇒ exit 2（进 Check 前拦，不许伪装成 ErrNoCoreFiles）
//	⑤ `--root` 缺值            ⇒ exit 2
//	⑥ 干净仓库 / 加违规 / 删违规 ⇒ PASS exit 0 / FAIL exit 3 / PASS exit 0；--by-file 下 FAIL 仍是纯 TSV
//	⑦ 删掉一个登记目录          ⇒ ERROR exit 1（无法判定 ≠ 通过）
//
// fixture 全在 t.TempDir() 里，目录清单**来自 corehygiene.CheckedDirs()**（不硬编码：
// 硬编码会与 naming.go 漂移，而漂移后的测试会替 bug 背书）。

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"rsi-platform/internal/governance/corehygiene"
)

// errNoGoToolchain 表示本机找不到 go 命令（此时跳过而不是失败：
// 二进制契约与本机工具链无关，CI 里一定有 go）。
var errNoGoToolchain = errors.New("找不到 go 命令（可用 COREHYGIENE_GO 指定）")

var (
	// cliBinaryPath 是 TestMain 构建出的 CLI 二进制路径。
	// 消费点：runCLI。
	cliBinaryPath string
	// cliBuildErr 是构建失败原因（nil = 构建成功）。
	// 消费点：cliBinary。
	cliBuildErr error
)

// TestMain 构建一次 CLI 二进制供全部用例复用。
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "corehygiene-cli-*")
	if err != nil {
		fmt.Fprintf(os.Stderr, "创建临时目录失败: %v\n", err)
		os.Exit(1)
	}
	cliBinaryPath = filepath.Join(dir, "corehygiene")

	goBin, ok := findGo()
	if !ok {
		cliBuildErr = errNoGoToolchain
	} else {
		build := exec.Command(goBin, "build", "-o", cliBinaryPath, ".")
		build.Env = append(os.Environ(), "CGO_ENABLED=0")
		if out, buildErr := build.CombinedOutput(); buildErr != nil {
			cliBuildErr = fmt.Errorf("go build 失败: %v\n%s", buildErr, out)
		}
	}

	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

// findGo 定位 go 命令：环境变量 → PATH → GOROOT（本项目 go 不在标准 PATH）。
//
// 消费点：TestMain。
func findGo() (string, bool) {
	if v := strings.TrimSpace(os.Getenv("COREHYGIENE_GO")); v != "" {
		return v, true
	}
	if p, err := exec.LookPath("go"); err == nil {
		return p, true
	}
	p := filepath.Join(runtime.GOROOT(), "bin", "go")
	if st, err := os.Stat(p); err == nil && !st.IsDir() {
		return p, true
	}
	return "", false
}

// cliBinary 返回可执行的 CLI 路径；构建失败则终止/跳过。
//
// 消费点：runCLI。
func cliBinary(t *testing.T) string {
	t.Helper()
	// 不许 Skip：找不到 go / 构建不出二进制时，退出码契约就是**没被验证**。
	// t.Skipf 会让 `-count=1 -v` 里这些用例以「未运行」的形态收场，而 `go test` 仍报 ok
	// —— 这是 QA 实测的假绿入口（V14 变异在那种环境完全失效）。
	// fail closed：证据缺失 ⇒ 红，不是静默绿。
	if cliBuildErr != nil {
		t.Fatalf("%v", cliBuildErr)
	}
	return cliBinaryPath
}

// runCLI 在 dir 下跑一次 CLI，返回 stdout / stderr / 退出码。
//
// 消费点：全部 CLI 契约用例。
func runCLI(t *testing.T, dir string, args ...string) (string, string, int) {
	t.Helper()
	cmd := exec.Command(cliBinary(t), args...)
	cmd.Dir = dir
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	exit := 0
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			t.Fatalf("运行 CLI 失败（非退出码错误）: %v", err)
		}
		exit = exitErr.ExitCode()
	}
	return stdout.String(), stderr.String(), exit
}

// cleanProbeBody 是干净探针（每个登记目录各放一个）。
const cleanProbeBody = "package probe\n\n// 探针：仅用于 CLI 契约测试。\nfunc cliProbe() {}\n"

// violationProbeBody 是带产品名违规的探针（FAIL 档用）。
const violationProbeBody = "package probe\n\n// StarRocks 探针：仅用于 CLI 契约测试。\nfunc cliProbe() {}\n"

// probeFileRel 是探针文件名（每个登记目录里各一份）。
const probeFileRel = "zz_cli_probe.go"

// writeFixtureFile 在 fixture 根下写一个文件（自动建目录）。
//
// 消费点：makeCoreFixture；TestCLIPassFailRoundTrip。
func writeFixtureFile(t *testing.T, root, rel, body string) {
	t.Helper()
	abs := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		t.Fatalf("建目录 %s 失败: %v", filepath.Dir(abs), err)
	}
	if err := os.WriteFile(abs, []byte(body), 0o644); err != nil {
		t.Fatalf("写 %s 失败: %v", rel, err)
	}
}

// makeCoreFixture 造一个「登记目录齐全、且每目录至少一个 .go」的临时仓库根（默认无违规）。
//
// ★ 为什么每个登记目录都要有文件：判定链的 ④b 把「目录存在但 0 个 .go」也判成
// ErrCoreDirMissing。只建目录不放文件的 fixture 会直接 ERROR，测试就永远到不了
// PASS/FAIL 分支 —— 那不是「fixture 更严格」，而是把契约测试变成了错误分支测试。
//
// 消费点：全部 CLI 契约用例。
func makeCoreFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	packages, flatDirs := corehygiene.CheckedDirs()
	for _, dir := range append(append([]string(nil), packages...), flatDirs...) {
		writeFixtureFile(t, root, filepath.Join(dir, probeFileRel), cleanProbeBody)
	}
	return root
}

// coreProbeDir 返回第一个登记包目录（fixture 里放违规探针的位置）。
//
// 消费点：TestCLIPassFailRoundTrip。
func coreProbeDir(t *testing.T) string {
	t.Helper()
	packages, _ := corehygiene.CheckedDirs()
	if len(packages) == 0 {
		t.Fatal("corehygiene.CheckedDirs() 返回了空的包清单：fixture 无处放探针")
	}
	return packages[0]
}

// TestCLIArgParsing 是 MN16 的前 5 种：参数解析与用法错误的退出码。
func TestCLIArgParsing(t *testing.T) {
	root := makeCoreFixture(t)

	t.Run("--by-file 不能被当成 root", func(t *testing.T) {
		// 在 fixture 目录里跑，默认 root="." 恰好就是 fixture。
		// 若 `--by-file` 被当成位置参数/路径，会走 usageError 或「根目录不可用」⇒ exit 2。
		stdout, stderr, exit := runCLI(t, root, "--by-file")
		if exit != 0 {
			t.Fatalf("期望 exit 0（干净 fixture ⇒ PASS），实得 %d\nstderr:\n%s", exit, stderr)
		}
		lines := strings.Split(strings.TrimRight(stdout, "\n"), "\n")
		if lines[0] != byFileHeader {
			t.Fatalf("--by-file 首行必须是表头 %q，实得 %q", byFileHeader, lines[0])
		}
		last := lines[len(lines)-1]
		if !strings.HasPrefix(last, "TOTAL\tfiles=") {
			t.Fatalf("--by-file 末行必须是 TOTAL 行（tail -1 要能直接用），实得 %q", last)
		}
		if !strings.Contains(last, "\tscanned=") {
			t.Fatalf("TOTAL 行必须含 scanned=（口径没变的自证），实得 %q", last)
		}
	})

	t.Run("未知参数 ⇒ exit 2", func(t *testing.T) {
		_, stderr, exit := runCLI(t, root, "--nope")
		if exit != 2 {
			t.Fatalf("期望 exit 2，实得 %d\n★ 用 go run 测时这里永远看到 1，所以本测试必须跑二进制", exit)
		}
		if !strings.Contains(stderr, "未知参数") || !strings.Contains(stderr, "用法") {
			t.Fatalf("stderr 必须打出错误原因与 usage，实得：\n%s", stderr)
		}
	})

	t.Run("位置参数 ⇒ exit 2", func(t *testing.T) {
		_, stderr, exit := runCLI(t, root, "./somedir")
		if exit != 2 {
			t.Fatalf("期望 exit 2，实得 %d\n★ flag.Parse() 不会替你拦位置参数，静默扫描 \".\" 比报错危险得多", exit)
		}
		if !strings.Contains(stderr, "位置参数") {
			t.Fatalf("stderr 必须说明拒绝了位置参数，实得：\n%s", stderr)
		}
	})

	t.Run("--root 不存在 ⇒ exit 2", func(t *testing.T) {
		_, stderr, exit := runCLI(t, root, "--root", "/nonexistent-corehygiene-probe")
		if exit != 2 {
			t.Fatalf("期望 exit 2（用法错误，不是无法判定），实得 %d", exit)
		}
		if !strings.Contains(stderr, "根目录不可用") {
			t.Fatalf("stderr 必须说明根目录不可用，实得：\n%s", stderr)
		}
	})

	t.Run("--root 缺值 ⇒ exit 2", func(t *testing.T) {
		_, stderr, exit := runCLI(t, root, "--root")
		if exit != 2 {
			t.Fatalf("期望 exit 2，实得 %d", exit)
		}
		if !strings.Contains(stderr, "缺少参数值") {
			t.Fatalf("stderr 必须说明缺值，实得：\n%s", stderr)
		}
	})

	t.Run("-h ⇒ exit 0 且打出用法", func(t *testing.T) {
		stdout, _, exit := runCLI(t, root, "-h")
		if exit != 0 {
			t.Fatalf("期望 exit 0，实得 %d", exit)
		}
		if !strings.Contains(stdout, "用法") {
			t.Fatalf("-h 必须把用法打到 stdout，实得：\n%s", stdout)
		}
		if !strings.Contains(stdout, "3 FAIL") {
			t.Fatalf("usage 必须写明四个退出码（含 FAIL ⇒ 3），实得：\n%s", stdout)
		}
	})

	t.Run("--root=PATH 形式可用", func(t *testing.T) {
		_, stderr, exit := runCLI(t, root, "--root="+root)
		if exit != 0 {
			t.Fatalf("--root=PATH 必须等价 --root PATH，实得 exit %d\nstderr:\n%s", exit, stderr)
		}
	})
}

// TestCLIPassFailRoundTrip 是 MN16 的 ⑥：PASS↔FAIL 往返 + 退出码 + 输出通道契约。
//
// 这条把 §4 Q5 的「构造自洽」落到 CLI 层：同一个 fixture 上依次变形，每一步都验
// 「退出码 / 结论行 / 明细」随输入变化。判据活性：FAIL 若仍 exit 0，本测试立刻红。
func TestCLIPassFailRoundTrip(t *testing.T) {
	root := makeCoreFixture(t)
	violationPath := filepath.Join(root, filepath.FromSlash(coreProbeDir(t)), "zz_cli_violation_probe.go")

	// ① 干净仓库 ⇒ PASS + exit 0。
	stdout, stderr, exit := runCLI(t, root)
	if exit != 0 {
		t.Fatalf("干净仓库应 exit 0，实得 %d\nstderr:\n%s", exit, stderr)
	}
	if !strings.Contains(stdout, "status=PASS") {
		t.Fatalf("期望 status=PASS，实得：\n%s", stdout)
	}
	if !strings.Contains(stdout, "违规 0") || !strings.Contains(stdout, "依赖边 0") {
		t.Fatalf("PASS 的两个数字必须可见（绝对零），实得：\n%s", stdout)
	}
	if strings.Contains(stdout, "基线") || strings.Contains(stderr, "基线") {
		t.Fatalf("P7b 起输出里不许再出现「基线」二字：\nstdout:\n%s\nstderr:\n%s", stdout, stderr)
	}

	// ② 加一条 starrocks 违规 ⇒ FAIL + exit 3。
	if err := os.WriteFile(violationPath, []byte(violationProbeBody), 0o644); err != nil {
		t.Fatalf("写违规探针失败: %v", err)
	}
	failOut, failErr, exit := runCLI(t, root)
	if exit != 3 {
		t.Fatalf("FAIL 必须 exit 3，实得 %d\n★ 若为 0 ⇒「fail 模式」在 CLI 这条路径上是假的（CLI 绿、门禁红）\nstdout:\n%s",
			exit, failOut)
	}
	if !strings.Contains(failOut, "status=FAIL") {
		t.Fatalf("期望 status=FAIL，实得：\n%s", failOut)
	}
	if !strings.Contains(failErr, "判定 FAIL") {
		t.Fatalf("stderr 必须打出判定 FAIL 的结论，实得：\n%s", failErr)
	}
	if !strings.Contains(failOut, "starrocks") {
		t.Fatalf("FAIL 时明细必须打出具体违规（便于定位），实得：\n%s", failOut)
	}
	if strings.Contains(failErr, "不是门禁") {
		t.Fatalf("P7b 起 CLI 与门禁同口径，不许再说「只做统计 / 不是门禁」：\n%s", failErr)
	}

	// ③ 删掉违规 ⇒ 回到 PASS + exit 0。
	if err := os.Remove(violationPath); err != nil {
		t.Fatalf("删违规探针失败: %v", err)
	}
	backOut, backErr, exit := runCLI(t, root)
	if exit != 0 {
		t.Fatalf("删除违规后应回到 exit 0，实得 %d\nstderr:\n%s", exit, backErr)
	}
	if !strings.Contains(backOut, "status=PASS") {
		t.Fatalf("删除违规后期望 status=PASS，实得：\n%s", backOut)
	}

	// ④ --by-file 下 FAIL：stdout 仍是**完整纯 TSV**，结论行走 stderr，退出码 3。
	if err := os.WriteFile(violationPath, []byte(violationProbeBody), 0o644); err != nil {
		t.Fatalf("重写违规探针失败: %v", err)
	}
	byFileOut, byFileErr, exit := runCLI(t, root, "--by-file")
	if exit != 3 {
		t.Fatalf("--by-file 下 FAIL 也必须 exit 3（退出码在输出完成之后决定），实得 %d", exit)
	}
	lines := strings.Split(strings.TrimRight(byFileOut, "\n"), "\n")
	if lines[0] != byFileHeader {
		t.Fatalf("stdout 首行必须仍是 TSV 表头（不许因为要非零退出就截断），实得 %q", lines[0])
	}
	if last := lines[len(lines)-1]; !strings.HasPrefix(last, "TOTAL\tfiles=") {
		t.Fatalf("stdout 末行必须仍是 TOTAL 行，实得 %q", last)
	}
	if strings.Contains(byFileOut, "status=") {
		t.Fatalf("stdout 必须保持纯 TSV（否则 tail -1 不再可靠）：\n%s", byFileOut)
	}
	if !strings.Contains(byFileOut, "zz_cli_violation_probe.go") {
		t.Fatalf("违规文件必须出现在 TSV 里，实得：\n%s", byFileOut)
	}
	if !strings.Contains(byFileErr, "status=FAIL") {
		t.Fatalf("by-file 模式的结论行必须打到 stderr，实得：\n%s", byFileErr)
	}
}

// TestCLIUndecidedExitCode 钉住「无法判定 ⇒ exit 1」。
//
// 造 ERROR 的手法：删掉一个**登记目录** ⇒ ErrCoreDirMissing。
// 这与 PASS/FAIL 的区别必须在退出码上可见，否则「环境坏了」会被读成「结论是 PASS」。
func TestCLIUndecidedExitCode(t *testing.T) {
	root := makeCoreFixture(t)

	packages, _ := corehygiene.CheckedDirs()
	if len(packages) == 0 {
		t.Fatal("corehygiene.CheckedDirs() 返回了空的包清单")
	}
	removed := filepath.Join(root, filepath.FromSlash(packages[len(packages)-1]))
	if err := os.RemoveAll(removed); err != nil {
		t.Fatalf("删登记目录失败: %v", err)
	}

	gotOut, gotErr, exit := runCLI(t, root)
	if exit != 1 {
		t.Fatalf("缺少登记目录必须 exit 1（无法判定），实得 %d\n★ 若为 0 ⇒ 环境故障被吞\nstdout:\n%s\nstderr:\n%s",
			exit, gotOut, gotErr)
	}
	if !strings.Contains(gotErr, "无法判定") {
		t.Fatalf("stderr 必须明写「无法判定（不是通过）」，实得：\n%s", gotErr)
	}
	if !strings.Contains(gotErr, "Core 目录缺失") {
		t.Fatalf("stderr 必须点明原因（Core 目录缺失），实得：\n%s", gotErr)
	}
	if strings.Contains(gotOut, "status=PASS") {
		t.Fatalf("无法判定绝不允许出现 status=PASS：\n%s", gotOut)
	}
}
