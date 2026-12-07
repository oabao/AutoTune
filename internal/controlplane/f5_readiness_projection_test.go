package controlplane

// 本文件是 F5 的守卫：节点 9 是**就绪结论的投影**，不是就绪检查。
//
// # 为什么需要机检（而不只是改名）
//
// 改名只影响了愿意读的人。真正的风险是「有人以为这里该做探测，于是在这里补一段
// 轮询」—— 那会让「谁来判就绪」变成两处，且两处结论随调用顺序漂移
// （`DeployAndWait` 里已经探测过，这里再探测一次就是对同一个事实做第二次判断）。

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"

	"rsi-platform/internal/experiment"
)

// TestReadinessNodeIsProjectionNotProbe 断言节点 9 对四种输入只做映射。
func TestReadinessNodeIsProjectionNotProbe(t *testing.T) {
	cases := []struct {
		name   string
		deploy *DeployOutput
		want   experiment.NodeStatus
		code   string
	}{
		{"缺部署结果", nil, experiment.NodeBlocked, "DEPLOY_MISSING"},
		{"跳过了就绪检查", &DeployOutput{SkippedReadiness: true}, experiment.NodeSkipped, ""},
		{"就绪为假", &DeployOutput{Ready: false}, experiment.NodeFailed, "NOT_READY"},
		{"就绪为真", &DeployOutput{Ready: true}, experiment.NodePassed, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			carried := &StageOutput{Deploy: c.deploy}
			_, st, code, _ := nodeProjectReadiness(carried, StageDeps{}, context.Background(),
				func(experiment.CleanupFunc) {},
				func() (context.Context, context.CancelFunc) {
					return context.WithCancel(context.Background())
				})
			if st != c.want {
				t.Fatalf("状态期望 %v，实际 %v", c.want, st)
			}
			if c.code != "" && code != c.code {
				t.Fatalf("原因码期望 %q，实际 %q", c.code, code)
			}
		})
	}
}

// TestReadinessNodeHasNoProbeCapability 是**结构**断言：本节点里没有探测动作。
//
// 一旦有人在这里补探测，它会红，迫使改的人先回答「为什么 DeployAndWait 的探测不够」。
func TestReadinessNodeHasNoProbeCapability(t *testing.T) {
	body := functionBodyOf(t, "stage_nodes_runtime.go", "nodeProjectReadiness")

	// 先确认真的定位到了函数体（否则下面的断言对一个空字符串也成立）。
	if !strings.Contains(body, "Deploy.Ready") {
		t.Fatalf("节点 9 没有读 Deploy.Ready —— 那它既不投影也不检查，是个空壳。\n取到的函数体：%q", body)
	}
	for _, banned := range []string{"HealthCheck(", "StartServe(", "time.Sleep(", "time.After("} {
		if strings.Contains(body, banned) {
			t.Fatalf("节点 9 里出现了 %q —— 它是**就绪结论的投影**，不是就绪检查。\n"+
				"探测已在 DeployAndWait 里完成；在这里再做一次会让「谁来判就绪」变成两处，"+
				"两处结论随调用顺序漂移（F5）。", banned)
		}
	}
}

// functionBodyOf 返回指定文件里某个顶层函数的**函数体源码**（已剥注释）。
func functionBodyOf(t *testing.T, path, fn string) string {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
	if err != nil {
		t.Fatalf("解析 %s 失败: %v", path, err)
	}
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取 %s 失败: %v", path, err)
	}
	buf := []byte(string(src))
	for _, group := range f.Comments {
		for _, c := range group.List {
			off := fset.Position(c.Pos()).Offset
			end := fset.Position(c.End()).Offset
			for i := off; i < end && i < len(buf); i++ {
				if buf[i] != '\n' {
					buf[i] = ' '
				}
			}
		}
	}
	for _, d := range f.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok || fd.Name == nil || fd.Name.Name != fn || fd.Body == nil {
			continue
		}
		start := fset.Position(fd.Body.Pos()).Offset
		end := fset.Position(fd.Body.End()).Offset
		return string(buf[start:end])
	}
	t.Fatalf("%s 里没找到函数 %s（改名/删除了？）", path, fn)
	return ""
}
