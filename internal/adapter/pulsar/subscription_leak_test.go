package pulsar

// 本文件守卫「正确性检查不泄漏订阅」。
//
// # 缺陷形态（本轮实测发现）
//
// `ValidateCorrectness` 每次用一个唯一订阅名消费 1000 条，注释写着
// 「唯一订阅名，避免旧订阅累积」—— 而唯一名**只解决读到旧消息**，
// 不解决订阅累积：Pulsar 的订阅是持久化的，不删就永久留在 broker 上。
//
// 实测：本机跑了几十次后攒到 **86 个**订阅。后果不是「磁盘占满」，而是
// broker 元数据扫描变慢 ⇒ 消费端从秒级退化到分钟级 ⇒ 触发 5 分钟超时
// ⇒ 正确性检查**假失败**。这个失败形态最坑的地方：它看起来像环境问题。
//
// # 守卫做什么
//
// 钉住三件事，缺一条都可能让泄漏回来：
//
//	① 订阅名唯一（否则会读到旧消息 ⇒ 假通过）
//	② 消费之后**显式**清理（不能只靠 defer —— 进程被 timeout 杀掉时 defer 不执行）
//	③ 清理失败不把成功判成失败（412 = 有活跃消费者，是正常竞态）

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"
)

// TestValidateCorrectnessCleansSubscription 钉住 ②。
func TestValidateCorrectnessCleansSubscription(t *testing.T) {
	body := pulsarFuncBody(t, "pulsar.go", "ValidateCorrectness")

	if !strings.Contains(body, "dropSubscription(") {
		t.Fatalf("ValidateCorrectness 没有清理订阅 —— 每次调用都会在 broker 上永久留下一个"+
			"（实测攒到 86 个后，消费从秒级退化到超时，正确性检查假失败）。\n函数体：%s", body)
	}
	// 必须**在 consume 之后**也显式清一次，不能只靠 defer：
	// 进程被 `go test -timeout` 杀掉时 defer 不执行。
	consumeIdx := strings.Index(body, `"consume"`)
	if consumeIdx < 0 {
		t.Fatal("找不到 consume 调用（实现改了？请同步本守卫）")
	}
	after := body[consumeIdx:]
	if !strings.Contains(after, "dropSubscription(") {
		t.Fatalf("清理只出现在 defer 里 —— 进程被测试框架超时杀掉时 defer 不会执行，"+
			"订阅照样泄漏。必须在 consume 返回后**显式**再清一次。")
	}
}

// TestSubscriptionNameIsUnique 钉住 ①。
func TestSubscriptionNameIsUnique(t *testing.T) {
	body := pulsarFuncBody(t, "pulsar.go", "ValidateCorrectness")
	if !strings.Contains(body, "time.Now().UnixNano()") {
		t.Fatal("订阅名不再包含纳秒时间戳 —— 复用固定订阅名会读到上一轮的消息，" +
			"让「消息无丢失」变成假通过")
	}
}

// TestDropSubscriptionToleratesActiveConsumer 钉住 ③。
//
// 「有活跃消费者」是正常竞态（消费端已退出，broker 回收有延迟），
// 不能把它判成错误 —— 否则一次**已经成功**的正确性检查会变成假失败。
func TestDropSubscriptionToleratesActiveConsumer(t *testing.T) {
	body := pulsarFuncBody(t, "pulsar.go", "dropSubscription")
	if !strings.Contains(body, "active connected consumers") {
		t.Fatalf("dropSubscription 没有容忍「有活跃消费者」这个正常竞态 —— "+
			"把它判成失败会让正确的检查假失败。\n函数体：%s", body)
	}
	// 必须是「只记日志」，不是 return err。
	if !strings.Contains(body, "log.Printf") && !strings.Contains(body, "log.") {
		t.Fatal("dropSubscription 失败时应当只记日志（不影响结果），而不是向上返回错误")
	}
}

// pulsarFuncBody 返回指定文件里某顶层函数的函数体源码。
func pulsarFuncBody(t *testing.T, path, fn string) string {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, nil, 0)
	if err != nil {
		t.Fatalf("解析 %s 失败: %v", path, err)
	}
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取 %s 失败: %v", path, err)
	}
	for _, d := range f.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok || fd.Name == nil || fd.Name.Name != fn || fd.Body == nil {
			continue
		}
		start := fset.Position(fd.Body.Pos()).Offset
		end := fset.Position(fd.Body.End()).Offset
		return string(src[start:end])
	}
	t.Fatalf("%s 里没找到函数 %s", path, fn)
	return ""
}
