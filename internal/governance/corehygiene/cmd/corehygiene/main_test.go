package main

// MN16：CLI 参数解析与退出码契约（docs/governance/p7a-design.md §11.2 / §7 MN16）。
//
// ★ 必须测**构建后的二进制**，不能测 `go run`：
//
//	$ go run ./scripts/prototype/corescan --nope ; echo $?   → 1   （程序内部 exit 2）
//	$ /tmp/corescan --nope ; echo $?                         → 2   （直接跑二进制）
//
// `go run` 把任何非 0 退出码塌陷成 1。用 go run 测，要么误以为 exit 2 已实现，要么误以为
// 它没实现 —— 两种结论都是错的。所以本文件在 TestMain 里 `go build` 一次，之后逐条跑二进制。
//
// 覆盖的 6 种情况（缺一条就是一个已知的假通过入口）：
//
//	① `--by-file` 单独传      ⇒ root=".", exit 0（D1 原样：flag 被当成路径会变成 exit 2）
//	② 未知参数 `--nope`        ⇒ exit 2
//	③ 位置参数 `./somedir`     ⇒ exit 2（Go 的 flag 包**不会**替你拦，必须自己判 NArg）
//	④ `--root /nonexistent`   ⇒ exit 2（进 Check 前拦，不许伪装成 ErrNoCoreFiles）
//	⑤ `--root` 缺值            ⇒ exit 2
//	⑥ 基线缺失                 ⇒ status=NO-BASELINE 且 exit 0；FAIL ⇒ exit 0
//
// fixture 全在 t.TempDir() 里：Core 目录清单**从真实仓库镜像**，不硬编码 ——
// 硬编码会与 naming.go 漂移，而漂移后的测试会替 bug 背书。

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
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
	if errors.Is(cliBuildErr, errNoGoToolchain) {
		t.Skipf("%v", cliBuildErr)
	}
	if cliBuildErr != nil {
		t.Fatalf("%v", cliBuildErr)
	}
	return cliBinaryPath
}

// runCLI 在 dir 下跑一次 CLI，返回 stdout / stderr / 退出码。
//
// 消费点：全部 MN16 用例。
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

// repoRoot 定位仓库根（用于镜像 internal/ 目录树）。
//
// 消费点：makeCoreFixture。
func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("取工作目录失败: %v", err)
	}
	for i := 0; i < 8; i++ {
		if _, statErr := os.Stat(filepath.Join(dir, "go.mod")); statErr == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	t.Fatalf("找不到 go.mod")
	return ""
}

// makeCoreFixture 造一个「Core 目录齐全」的临时仓库根（默认无违规、无基线）。
//
// 目录清单从真实仓库的 internal/ 镜像而来：只在真实存在的地方建目录，
// 因此命名常量改名后这里自动跟上，不会出现「测试替过期口径背书」。
//
// 消费点：全部 MN16 用例。
func makeCoreFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	repo := repoRoot(t)
	internal := filepath.Join(repo, "internal")

	walkErr := filepath.WalkDir(internal, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			return nil
		}
		rel, relErr := filepath.Rel(repo, p)
		if relErr != nil {
			return relErr
		}
		rel = filepath.ToSlash(rel)
		// 守卫自身不是 Core（也不该出现在扫描结果里），镜像它只会制造噪音。
		if rel == "internal/governance" || strings.HasPrefix(rel, "internal/governance/") {
			return nil
		}
		return os.MkdirAll(filepath.Join(root, filepath.FromSlash(rel)), 0o755)
	})
	if walkErr != nil {
		t.Fatalf("镜像 internal/ 目录树失败: %v", walkErr)
	}

	writeProbeFile(t, root, false)
	return root
}

// writeProbeFile 在 fixture 的 Core 包里放一个探针文件。
//
// 消费点：makeCoreFixture（干净态）与 TestCLINoBaselineThenFail（违规态）。
func writeProbeFile(t *testing.T, root string, withViolation bool) {
	t.Helper()
	body := "package controlplane\n\n// 探针：仅用于 CLI 契约测试。\nfunc cliProbe() {}\n"
	if withViolation {
		body = "package controlplane\n\n// StarRocks 探针：仅用于 CLI 契约测试。\nfunc cliProbe() {}\n"
	}
	path := filepath.Join(root, "internal", "controlplane", "zz_cli_probe.go")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("写探针文件失败: %v", err)
	}
}

var (
	digestPattern  = regexp.MustCompile(`口径指纹 ([0-9a-f]+)`)
	scannedPattern = regexp.MustCompile(`文件 (\d+) `)
)

// parseDigestAndScanned 从汇总输出里取口径指纹与扫描文件数。
//
// 为什么不去 import corehygiene 直接算 digest：那会绕开 CLI 的输出契约。
// 这本身也是一条断言 —— 汇总输出必须让人能读到这两个字段（TOTAL 行的 `scanned=` 同源）。
//
// 消费点：TestCLINoBaselineThenFail 写基线时用。
func parseDigestAndScanned(t *testing.T, stdout string) (string, int) {
	t.Helper()
	digestMatch := digestPattern.FindStringSubmatch(stdout)
	if digestMatch == nil {
		t.Fatalf("输出里找不到口径指纹（契约要求汇总里必须打）：\n%s", stdout)
	}
	scannedMatch := scannedPattern.FindStringSubmatch(stdout)
	if scannedMatch == nil {
		t.Fatalf("输出里找不到扫描文件数：\n%s", stdout)
	}
	scanned := 0
	if _, err := fmt.Sscanf(scannedMatch[1], "%d", &scanned); err != nil {
		t.Fatalf("解析扫描文件数失败: %v", err)
	}
	return digestMatch[1], scanned
}

// writeEmptyBaseline 在 fixture 里写一份「零违规」基线（digest 必须与当前口径一致）。
//
// 消费点：TestCLINoBaselineThenFail。
func writeEmptyBaseline(t *testing.T, root, digest string, filesScanned int) {
	t.Helper()
	body := fmt.Sprintf(
		"{\n  \"schema_version\": 1,\n  \"core_dir_digest\": %q,\n  \"generated_at\": \"2026-01-01T00:00:00Z\",\n"+
			"  \"files_scanned\": %d,\n  \"violations\": [],\n  \"dependency_edges\": []\n}\n",
		digest, filesScanned)
	dir := filepath.Join(root, "docs", "governance")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("建基线目录失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "core-hygiene-baseline.json"), []byte(body), 0o644); err != nil {
		t.Fatalf("写基线失败: %v", err)
	}
}

// TestCLIArgParsing 是 MN16 的前 5 种：参数解析与用法错误的退出码。
func TestCLIArgParsing(t *testing.T) {
	root := makeCoreFixture(t)

	t.Run("--by-file 不能被当成 root（D1 原样）", func(t *testing.T) {
		// 在 fixture 目录里跑，默认 root="." 恰好就是 fixture。
		// 若 `--by-file` 被当成位置参数/路径，会走 usageError 或「根目录不可用」⇒ exit 2。
		stdout, stderr, exit := runCLI(t, root, "--by-file")
		if exit != 0 {
			t.Fatalf("期望 exit 0（报告产出成功），实得 %d\nstderr:\n%s", exit, stderr)
		}
		lines := strings.Split(strings.TrimRight(stdout, "\n"), "\n")
		if lines[0] != byFileHeader {
			t.Fatalf("--by-file 首行必须是表头 %q，实得 %q\nD1 的形态就是「传了参数、工具返回 0 命中」", byFileHeader, lines[0])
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
	})

	t.Run("--root=PATH 形式可用", func(t *testing.T) {
		_, stderr, exit := runCLI(t, root, "--root="+root)
		if exit != 0 {
			t.Fatalf("--root=PATH 必须等价 --root PATH，实得 exit %d\nstderr:\n%s", exit, stderr)
		}
	})
}

// TestCLINoBaselineThenFail 是 MN16 的后两种：NO-BASELINE 降级与 FAIL 退出 0。
//
// 顺带把「写基线 → 加违规 → FAIL」整条链走一遍，证明 CLI 的统计数字来自 Report
// （与门禁同一真相源）。
func TestCLINoBaselineThenFail(t *testing.T) {
	root := makeCoreFixture(t)

	// ① 无基线：统计必须照常可用（T01 期间就是这个状态），结论明写 NO-BASELINE。
	stdout, stderr, exit := runCLI(t, root)
	if exit != 0 {
		t.Fatalf("基线缺失时应 exit 0（只统计），实得 %d\nstderr:\n%s", exit, stderr)
	}
	if !strings.Contains(stdout, "status=NO-BASELINE") {
		t.Fatalf("基线缺失时结论行必须是 status=NO-BASELINE，实得：\n%s", stdout)
	}
	if !strings.Contains(stdout, "仅统计，不是通过") {
		t.Fatalf("NO-BASELINE 必须自带「不是通过」的说明，否则会被读成干净：\n%s", stdout)
	}

	digest, scanned := parseDigestAndScanned(t, stdout)

	// ② 写零违规基线后：干净仓库必须 PASS 且 exit 0。
	writeEmptyBaseline(t, root, digest, scanned)
	stdout, stderr, exit = runCLI(t, root)
	if exit != 0 {
		t.Fatalf("PASS 应 exit 0，实得 %d\nstderr:\n%s", exit, stderr)
	}
	if !strings.Contains(stdout, "status=PASS") {
		t.Fatalf("期望 status=PASS，实得：\n%s", stdout)
	}

	// ③ 加一条违规 ⇒ FAIL，但退出码仍是 0，且 stderr 有显式声明。
	writeProbeFile(t, root, true)
	_, stderr, exit = runCLI(t, root)
	if exit != 0 {
		t.Fatalf("FAIL 必须 exit 0（P1 期间按设计一定有违规，非 0 会让统计脚本每一步都失败），实得 %d", exit)
	}
	if !strings.Contains(stderr, "判定 FAIL") || !strings.Contains(stderr, "不是门禁") {
		t.Fatalf("FAIL 时 stderr 必须显式声明「只统计、不是门禁」，实得：\n%s", stderr)
	}

	// ④ by-file 模式下结论行走 stderr，stdout 保持纯 TSV。
	byFileOut, byFileErr, exit := runCLI(t, root, "--by-file")
	if exit != 0 {
		t.Fatalf("--by-file 下 FAIL 也应 exit 0，实得 %d", exit)
	}
	lines := strings.Split(strings.TrimRight(byFileOut, "\n"), "\n")
	if last := lines[len(lines)-1]; !strings.HasPrefix(last, "TOTAL\tfiles=") {
		t.Fatalf("--by-file 的末行必须仍是 TOTAL，实得 %q", last)
	}
	if strings.Contains(byFileOut, "status=") {
		t.Fatalf("stdout 必须保持纯 TSV（否则 tail -1 不再可靠）：\n%s", byFileOut)
	}
	if !strings.Contains(byFileErr, "status=FAIL") {
		t.Fatalf("by-file 模式的结论行必须打到 stderr，实得：\n%s", byFileErr)
	}
}

// TestCLIUndecidedExitCode 钉住「无法判定 ⇒ exit 1」：只有缺基线才降级成 0，
// 口径漂移必须 exit 1。否则 NO-BASELINE 的降级会悄悄吞掉真正的环境故障。
func TestCLIUndecidedExitCode(t *testing.T) {
	root := makeCoreFixture(t)

	// 先拿当前口径指纹，再写一份**digest 故意错**的基线。
	stdout, _, exit := runCLI(t, root)
	if exit != 0 {
		t.Fatalf("NO-BASELINE 阶段应 exit 0，实得 %d", exit)
	}
	_, scanned := parseDigestAndScanned(t, stdout)
	writeEmptyBaseline(t, root, "0000000000000000", scanned)

	gotOut, gotErr, exit := runCLI(t, root)
	if exit != 1 {
		t.Fatalf("口径漂移必须 exit 1（无法判定），实得 %d\n★ 若为 0 ⇒ 降级范围过宽，环境故障被吞\nstdout:\n%s\nstderr:\n%s",
			exit, gotOut, gotErr)
	}
	if !strings.Contains(gotErr, "无法判定") {
		t.Fatalf("stderr 必须明写「无法判定（不是通过）」，实得：\n%s", gotErr)
	}
	if strings.Contains(gotOut, "status=PASS") {
		t.Fatalf("口径漂移绝不允许出现 status=PASS：\n%s", gotOut)
	}
}
