package controlplane

// 本文件是 N34 的机检：两个「Dispatcher」必须保持职责不重叠。
//
// # 问题形态
//
//	controlplane.WorkerExperimentDispatcher —— ③→④ 转换器（ExperimentRequest → JobSpec
//	    → 等结果 → ExperimentResult）。不排队、不持租约。
//	worker.Dispatcher —— 执行面（Job 队列 + 租约 + 回写 + 幂等 + 过期重排）。
//
// 名字里都有 Dispatcher，且前者还带 `Worker` 前缀 —— 读代码的人极容易把
// 「它排队」当成事实。这是全项目最易再次误读处。
//
// # 为什么用机检而不是只写注释
//
// 注释只在有人读到那个位置时起作用；而误读恰恰发生在**没读到**那一行的人身上。
// 机检钉住三条可判的结构事实：
//
//	① 本类型**没有** jobs/queue/lease 一类字段（它不排队）
//	② 本类型**没有**实现 worker.Dispatcher 的方法集（两者不可互相替换）
//	③ 两个类型名不同包，不会在同一个 import 里撞名（撞名会迫使调用方起别名，
//	   而别名（`cpDispatcher` / `wDispatcher`）会让「到底是哪一个」更难读）
//
// 前两条是「它们确实是两件事」的证据；第三条防止未来有人把本类型搬进 worker 包。

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"
)

// TestTwoDispatchersAreDistinct 是 N34 的主断言。
func TestTwoDispatchersAreDistinct(t *testing.T) {
	// ① 本类型不排队：字段里不许有 jobs / queue / lease。
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "experiment_dispatcher_production.go", nil, 0)
	if err != nil {
		t.Fatalf("解析本包失败: %v", err)
	}
	var structType *ast.StructType
	for _, d := range f.Decls {
		gd, ok := d.(*ast.GenDecl)
		if !ok || gd.Tok != token.TYPE {
			continue
		}
		for _, spec := range gd.Specs {
			ts, ok := spec.(*ast.TypeSpec)
			if !ok || ts.Name.Name != "WorkerExperimentDispatcher" {
				continue
			}
			structType, _ = ts.Type.(*ast.StructType)
		}
	}
	if structType == nil {
		t.Fatal("没找到 WorkerExperimentDispatcher 的结构体定义（类型改名了？本守卫需要同步）")
	}
	banned := map[string]string{
		"jobs":  "Job 队列属于 worker.Dispatcher，本类型是转换器",
		"queue": "排队属于 worker.Dispatcher",
		"lease": "租约属于 worker.Dispatcher / Manager",
		"mgr":   "Manager 指针意味着本类型在调度，而不是只做转换",
	}
	var fields int
	for _, fld := range structType.Fields.List {
		fields++
		for _, name := range fld.Names {
			low := strings.ToLower(name.Name)
			for b, why := range banned {
				if strings.Contains(low, b) {
					t.Fatalf("WorkerExperimentDispatcher 出现了字段 %q：%s。\n"+
						"两个 Dispatcher 的边界一旦模糊，「它到底排不排队」就再次不可判（N34）",
						name.Name, why)
				}
			}
		}
	}
	if fields == 0 {
		t.Fatal("结构体没有任何字段 —— 守卫会永远绿，先确认类型没被清空")
	}

	// ② 两者方法集不重叠：本类型不许实现 DispatchAndWait（那是 worker.Dispatcher 的能力）。
	code := mustRead(t, "experiment_dispatcher_production.go")
	if strings.Contains(code, "func (d *WorkerExperimentDispatcher) DispatchAndWait(") {
		t.Fatal("WorkerExperimentDispatcher 不该自己实现 DispatchAndWait —— " +
			"那是 worker.Dispatcher 的能力，本类型只经 workerDispatcherBackend 调用它")
	}
	// 它应当**依赖**那个接口，而不是复制它的实现。
	if !strings.Contains(code, "workerDispatcherBackend") {
		t.Fatal("WorkerExperimentDispatcher 必须通过 workerDispatcherBackend 接口调用执行面（边界声明）")
	}

	// ③ 两个类型在不同包：worker 包里不许出现同名类型。
	if _, err := os.Stat("../worker/dispatcher.go"); err != nil {
		t.Fatalf("找不到 ../worker/dispatcher.go: %v", err)
	}
	workerCode := mustRead(t, "../worker/dispatcher.go")
	if strings.Contains(workerCode, "type WorkerExperimentDispatcher") {
		t.Fatal("worker 包里出现了 WorkerExperimentDispatcher —— 两个同名类型同包会让「哪个是哪个」彻底不可判（N34）")
	}
}

// TestBothDispatchersDeclareTheBoundary 钉住「区分声明」这件事本身。
//
// 机检能防住「职责被合并」，防不住「有人删掉了那段说明」。注释删掉后
// 代码仍然能编译、测试仍然全绿，而 N34 恰好是一条**只关于可读性**的遗留项。
func TestBothDispatchersDeclareTheBoundary(t *testing.T) {
	// 用原始源码（含注释），不能剥注释 —— 这里要断言的就是注释存在。
	a := mustRead(t, "experiment_dispatcher_production.go")
	for _, want := range []string{"同名不同物", "worker.Dispatcher"} {
		if !strings.Contains(a, want) {
			t.Fatalf("WorkerExperimentDispatcher 的文档必须写明与 worker.Dispatcher 的区别（缺 %q）", want)
		}
	}
	b := mustRead(t, "../worker/dispatcher.go")
	for _, want := range []string{"同名不同物", "WorkerExperimentDispatcher"} {
		if !strings.Contains(b, want) {
			t.Fatalf("worker.Dispatcher 的文档必须反向指明与 WorkerExperimentDispatcher 的区别（缺 %q）", want)
		}
	}
}

// mustRead 读取原始文件（不剥注释）。
func mustRead(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取 %s 失败: %v", path, err)
	}
	return string(b)
}
