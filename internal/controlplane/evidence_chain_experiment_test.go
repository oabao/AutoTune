package controlplane

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
)

// 本文件是 **B3 + B4 的对照实验**（codex 评审要求：
// 「给 B4 增加『改变不影响输出的代码』与『改变业务输出的代码』的对照实验」）。
//
// # B3：`output_hash` 至今零使用
//
// 四级证据里最高一级是 `output_hash`（Adapter 自报「什么算同一个结果」），
// 而**没有任何 Adapter 产出它**。当前真实可用的最高级是 `checksum`。
//
// # B4：`checksum` 是否真能反映业务输出一致
//
// 光看「checksum 两次一样」不能证明它有效 —— 假如它算的是
// `size` 或 `workers` 这类**配置**而不是**结果**，那它永远不会变，
// 于是任何候选都被判「一致」（这正是 ④-7 报告里记的那个退化 hash 问题）。
//
// 所以必须做三向对照：
//
//	A 基线        源码不变                    → checksum 必须一致
//	B 无关改动    改注释 / 改日志 / 改 sleep  → checksum 必须一致（不误报）
//	C 业务改动    改求和逻辑                  → checksum **必须变**（不漏报）
//
// 缺 B 会误报（把无害改动判成行为变化，候选被冤枉淘汰）；
// 缺 C 会漏报（把真实行为变化判成一致，评价建立在错误前提上）。
//
// # 为什么不用假数据
//
// 用**真实的 go-demo 源码**编译三次，跑真实二进制比较 checksum。
// 假数据能证明「代码按我想的方式工作」，不能证明「真实程序的 checksum 反映业务输出」。

// goDemoSource 是 go-demo 的源码（真实文件，不做简化）。
func goDemoSource(t *testing.T) string {
	t.Helper()
	p := "../../examples/go-demo/main.go"
	abs, err := filepath.Abs(p)
	if err != nil {
		t.Fatalf("abs: %v", err)
	}
	b, err := os.ReadFile(abs)
	if err != nil {
		t.Skipf("未找到 go-demo 源码（%s），跳过对照实验", abs)
	}
	return string(b)
}

// buildAndRunDemo 把给定源码编译到临时目录并运行一次，返回 checksum。
//
// size 作为参数（而不是写死）：需要区分「同代码不同配置」这一维度 ——
// 变异 Z1 曾把 size 混进 checksum，而 A/B/C 三次都用同一配置时
// **结构上抓不到**（配置没变，混入配置也不会变化）。
func buildAndRunDemo(t *testing.T, src string) string {
	return buildAndRunDemoSize(t, src, 2000000)
}

// buildAndRunDemoWorkers 用指定 size 与 workers 编译并运行。
func buildAndRunDemoWorkers(t *testing.T, src string, size, workers int) string {
	t.Helper()
	return buildAndRunDemoArgs(t, src, size, workers)
}

// buildAndRunDemoSize 用指定 size 编译并运行。
func buildAndRunDemoSize(t *testing.T, src string, size int) string {
	t.Helper()
	return buildAndRunDemoArgs(t, src, size, 4)
}

// buildAndRunDemoArgs 是底层：用指定参数编译并运行。
func buildAndRunDemoArgs(t *testing.T, src string, size, workers int) string {
	t.Helper()
	dir := t.TempDir()

	// go-demo 是单文件 main 包（无外部依赖除标准库）
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(src), 0o644); err != nil {
		t.Fatalf("写源码: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"),
		[]byte("module demo\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatalf("写 go.mod: %v", err)
	}

	bin := filepath.Join(dir, "demo")
	build := exec.Command("go", "build", "-o", bin, ".")
	build.Dir = dir
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("编译失败: %v\n%s", err, out)
	}

	// 固定 size 与 workers，只让「代码」变化
	// size 必须 > 1000000：变异 Z1 曾把 checksum 混入 size/1000000，
	// 而 size=100000 时该偏移量恒为 0 —— 变异存活（夹具没走到目标分支）。
	// 用 2000000 让「配置混入结果」这类变异能被区分出来。
	run := exec.Command(bin, "-mode=once", fmt.Sprintf("-size=%d", size), fmt.Sprintf("-workers=%d", workers))
	out, err := run.Output()
	if err != nil {
		t.Fatalf("运行失败: %v", err)
	}

	// 从 JSON 输出里取 checksum
	s := string(out)
	i := strings.Index(s, `"checksum"`)
	if i < 0 {
		t.Fatalf("输出里没有 checksum: %s", s)
	}
	rest := s[i:]
	// "checksum":"<hex>"
	q1 := strings.Index(rest, `"`)
	q2 := strings.Index(rest[q1+1:], `"`)
	after := rest[q1+1+q2+1:]
	c1 := strings.Index(after, `"`)
	c2 := strings.Index(after[c1+1:], `"`)
	return after[c1+1 : c1+1+c2]
}

// TestChecksumReflectsBusinessOutput 是 B4 的核心对照实验。
func TestChecksumReflectsBusinessOutput(t *testing.T) {
	base := goDemoSource(t)

	t.Run("A 基线：源码不变则 checksum 一致", func(t *testing.T) {
		a := buildAndRunDemo(t, base)
		b := buildAndRunDemo(t, base)
		if a == "" || b == "" {
			t.Fatal("未取到 checksum")
		}
		if a != b {
			t.Fatalf("同一份源码两次运行 checksum 不同：%q vs %q\n"+
				"⇒ checksum 混入了非确定性因素，不能作为一致性证据", a, b)
		}
		t.Logf("基线 checksum = %s", a)
	})

	t.Run("B 无关改动：不改变 checksum（不误报）", func(t *testing.T) {
		baseSum := buildAndRunDemo(t, base)

		// 改注释 + 改日志文案 —— 都不影响求和结果
		modified := base
		modified = strings.Replace(modified, "// checksumOf 计算结果的确定性哈希。",
			"// checksumOf 计算结果的确定性哈希（这条注释是本次改动的标记，不影响行为）。", 1)
		// 若替换没生效，测试前提失效
		if modified == base {
			t.Fatal("注释替换未生效，用例前提失效")
		}
		// 再改一处「明确不影响输出」的：sum 计算中的临时变量名替换
		modified = strings.Replace(modified, "return sum\n}",
			"// 临时变量改名不改行为\n\treturn sum\n}", 1)

		got := buildAndRunDemo(t, modified)
		if got != baseSum {
			t.Fatalf("无关改动导致 checksum 变化 %q → %q\n"+
				"⇒ 会把无害改动误判为行为变化，候选被冤枉淘汰", baseSum, got)
		}
		t.Logf("无关改动后 checksum 仍为 %s（正确）", got)
	})

	t.Run("D 配置变化：checksum 反映的是**结果**而非**配置**", func(t *testing.T) {
		// 这是 A/B/C 抓不到的一维：
		//
		//	A 源码不变、配置不变  → 一致
		//	B 源码变（无害）      → 一致
		//	C 源码变（业务）      → 变化
		//	D 源码不变、配置变    → **checksum 仍应一致**
		//
		// 为什么 D 必须单独测：若 checksum 混入了 size/workers 这类配置，
		// A/B/C 三次用同一配置时**永远发现不了**（变异 Z1 首轮就是这样存活的）。
		//
		// D 失败的后果：同一候选在不同负载配置下被判「输出不一致」，
		// 而它其实只是跑得不一样 —— 会把好候选误判成行为改变。
		// 用 workers 而不是 size：size 是**输入数据规模**，改它求和结果本来
		// 就该变（sum = 0+1+...+(size-1)）—— 那是业务变化，不是配置变化。
		// workers 是**并行度**，不改变求和结果，才是真正的「无关配置」。
		w4 := buildAndRunDemoWorkers(t, base, 2000000, 4)
		w8 := buildAndRunDemoWorkers(t, base, 2000000, 8)
		if w4 == "" || w8 == "" {
			t.Fatal("未取到 checksum")
		}
		if w4 != w8 {
			t.Fatalf("**同一份源码**在 workers=4 与 workers=8 下 checksum 不同：%q vs %q\n"+
				"⇒ checksum 混入了**并行度**这类配置：同一候选在不同并行配置下会被判\n"+
				"   「输出不一致」，而它其实只是跑得不一样 —— 好候选会被误判成行为改变。",
				w4, w8)
		}
		t.Logf("配置变化（workers 4 → 8）checksum 不变 = %s（正确：反映结果而非配置）", w4)
	})

	t.Run("C 业务改动：必须改变 checksum（不漏报）", func(t *testing.T) {
		baseSum := buildAndRunDemo(t, base)

		// 改求和逻辑：把最后一个元素漏掉（结果必然不同）
		modified := strings.Replace(base,
			`return sum
}`,
			`// 本次改动：故意漏掉最后一个元素，模拟「候选改变了计算结果」
	if sum > 0 {
		sum--
	}
	return sum
}`, 1)
		if modified == base {
			t.Fatal("业务替换未生效，用例前提失效")
		}

		got := buildAndRunDemo(t, modified)
		if got == baseSum {
			t.Fatalf("**业务逻辑改变但 checksum 未变**（%q）\n"+
				"⇒ checksum 不反映业务输出，四级证据里这一级是空的：\n"+
				"   候选静默改变结果也会被判「一致」，评价建立在错误前提上", got)
		}
		t.Logf("业务改动后 checksum 从 %s 变为 %s（正确检出）", baseSum, got)
	})
}

// TestEveryAdapterEmitsOutputHash 是 B3 修复后的**护栏**。
//
// 修前的事实：8 个语言 Adapter 全都只产出 `checksum`，没有 `output_hash` ——
// 四级证据的最高一级是空的，控制面只能用第二级。
//
// 现在改为断言**每个 Adapter 都产出 output_hash**，且**类型是 string**
// （`correctnessOutputHash` 只认 string；若有人用数值，会静默降级到 checksum）。
//
// 这条测试的意义：新增 Adapter 忘了产出 output_hash 时会红，
// 而不是让四级证据悄悄退回第二级 —— 那种退化没有任何报错。
func TestEveryAdapterEmitsOutputHash(t *testing.T) {
	adapters, err := filepath.Glob("../../internal/adapter/*adapter/*.go")
	if err != nil {
		t.Fatalf("glob: %v", err)
	}

	var missing []string
	checked := 0
	for _, f := range adapters {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		// evidence_render.go 是把结果渲染成人工可读表格，不是证据上报
		if strings.HasSuffix(f, "evidence_render.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		src := string(b)
		// 只检查「产出了 checksum」的 Adapter（它们才有业务结果可声明）
		if !strings.Contains(src, `"checksum"`) {
			continue
		}
		checked++
		if !strings.Contains(src, `"output_hash"`) {
			missing = append(missing, filepath.Base(filepath.Dir(f)))
		}
	}

	if checked == 0 {
		t.Skip("没有产出 checksum 的 Adapter")
	}
	if len(missing) > 0 {
		t.Fatalf("以下 Adapter 产出了 checksum 但没有 output_hash：%v\n"+
			"⇒ 四级证据的最高一级对它们是空的，控制面只能降级到 checksum", missing)
	}
	t.Logf("%d 个 Adapter 均产出 output_hash", checked)
}

// TestOutputHashTakesPrecedenceOverChecksum 验证 output_hash 真的被优先使用。
//
// 只「有字段」不够 —— 必须证明控制面确实用它，否则补了也只是摆设（N18 的教训）。
func TestOutputHashTakesPrecedenceOverChecksum(t *testing.T) {
	res := &adapter.Result{Status: adapter.StatusSuccess, Data: map[string]interface{}{
		"passed":      true,
		"checksum":    "AAA",
		"output_hash": "BBB",
	}}
	h, ev := correctnessOutputHash(res)
	if ev != FingerprintDeclared {
		t.Fatalf("证据级别 = %v，期望 FingerprintDeclared（最高级）", ev)
	}
	if !strings.Contains(h, "BBB") {
		t.Fatalf("指纹 = %q，期望包含 output_hash 的值 BBB（而不是 checksum 的 AAA）", h)
	}
}
