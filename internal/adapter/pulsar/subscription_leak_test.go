package pulsar

// 本文件守卫「正确性检查不泄漏订阅」。
//
// # 缺陷形态（本轮实测发现）
//
// `ValidateCorrectness` 每次用一个唯一订阅名消费一批量消息（当时是 1000 条，
// P1-env 后为 500 条），注释写着「唯一订阅名，避免旧订阅累积」——
// 而唯一名**只解决各次检查互不干扰**，不解决订阅累积：
// Pulsar 的订阅是持久化的，不删就永久留在 broker 上。
//
// （P1-env 另修了一处：读懂旧消息的问题改由「消息内容带本次唯一 token」解决，
//  唯一订阅名不承担这个职责 —— 原注释把它当成解决手段是错的。）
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
//
// P1-env 后 ValidateCorrectness 改用**唯一主题**（每检查一次建一个 rsi-correctness-<tag>），
// 因此清理动作升级为 dropTopic（它内部先删订阅、再删主题，比只删订阅更彻底）。
// 本守卫接受两者之一：只删订阅是「不泄漏订阅」，删主题是「连主题也不泄漏」，
// 后者是前者的超集 —— 但**必须至少有一种**，不能一个都没有。
func TestValidateCorrectnessCleansSubscription(t *testing.T) {
	body := pulsarFuncBody(t, "pulsar.go", "ValidateCorrectness")

	cleans := func(src string) bool {
		return strings.Contains(src, "dropTopic(") || strings.Contains(src, "dropSubscription(")
	}
	if !cleans(body) {
		t.Fatalf("ValidateCorrectness 没有清理订阅/主题 —— 每次调用都会在 broker 上永久留下一个"+
			"（实测攒到 86 个订阅后，消费从秒级退化到超时，正确性检查假失败）。\n函数体：%s", body)
	}
	// 必须**在 consume 之后**也显式清一次，不能只靠 defer：
	// 进程被 `go test -timeout` 杀掉时 defer 不执行。
	consumeIdx := strings.Index(body, `"consume"`)
	if consumeIdx < 0 {
		t.Fatal("找不到 consume 调用（实现改了？请同步本守卫）")
	}
	after := body[consumeIdx:]
	if !cleans(after) {
		t.Fatalf("清理只出现在 defer 里 —— 进程被测试框架超时杀掉时 defer 不会执行，" +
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

// TestRunAdminKeepsErrorOutput 钉住「runAdmin 必须把命令输出带进 error」。
//
// # 为什么需要这条守卫（P1-env 实测）
//
// 原实现是 `_, err := runTool(...)`，把 stdout/stderr 丢掉，error 只剩 `exit status 1`。
// 于是两个按错误**内容**分流的容错判断全部失效：
//
//	dropSubscription 的 "active connected consumers"（412 正常竞态）
//	dropTopic 的 "not found"（幂等重入）
//
// 它们匹配的是一个永远不会出现的子串 —— 容错是死代码，每轮都打无意义的「删除失败」警告。
//
// 这类缺陷静默且持久：代码看着有容错，实际没有。所以用守卫钉死「输出必须进 error」。
func TestRunAdminKeepsErrorOutput(t *testing.T) {
	body := pulsarFuncBody(t, "pulsar.go", "runAdmin")
	if !strings.Contains(body, "string(out)") {
		t.Fatalf("runAdmin 没有把命令输出带进 error —— 调用方按错误内容分流的容错"+
			"（\"active connected consumers\" / \"not found\"）会全部失配，变成死代码。\n函数体：%s", body)
	}
	if strings.Contains(body, "_, err := runTool") {
		t.Fatal("runAdmin 又丢弃了 runTool 的输出（`_, err :=`）—— 这正是本轮修复的缺陷形态")
	}
}
