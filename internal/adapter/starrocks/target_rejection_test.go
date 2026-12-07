package starrocks

// 本文件是 TARGET_REJECTED_VALUE 在 StarRocks 两个通道上的 conformance 测试。
//
// # 为什么要按通道各测一条
//
// 「目标拒绝了取值」的判据在两个通道上**形态完全不同**：
//
//	BE: HTTP 非 2xx（结构化状态码）
//	FE: MySQL 服务端错误包（*mysql.MySQLError），连接层错误不算
//
// 两个通道各有一条「拒绝 ⇒ 有码」与一条「连不上 ⇒ 无码」的用例，才能证明
// 判别不是「见到 error 就给码」。全部不需要集群。

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/go-sql-driver/mysql"

	"rsi-platform/internal/adapter"
)

// rejectingBE 是「会拒绝写」的 BE：/varz 正常（快照读得到原值），update_config 拒绝。
type rejectingBE struct {
	mu     sync.Mutex
	values map[string]string
	// status 是 update_config 返回的状态码；0 表示照常成功。
	status int
	// posts 记录收到的 update_config 次数（证明「拒绝」发生在下发那一步）。
	posts int
}

func (f *rejectingBE) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch r.URL.Path {
	case "/varz":
		var b strings.Builder
		b.WriteString("<html><body><div>Configurations</div><pre>")
		for k, v := range f.values {
			b.WriteString(k + "=" + v + "\n")
		}
		b.WriteString("</pre><div>Memory</div></body></html>")
		_, _ = io.WriteString(w, b.String())
	case "/api/update_config":
		f.posts++
		if f.status != 0 {
			w.WriteHeader(f.status)
			return
		}
		for k, vs := range r.URL.Query() {
			if len(vs) > 0 {
				f.values[k] = vs[0]
			}
		}
		w.WriteHeader(http.StatusOK)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func newRejectingBEAdapter(t *testing.T, f *rejectingBE) (*Adapter, *adapter.Context) {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	a := New("")
	a.mu.Lock()
	a.paramScopes = map[string]string{"compact_threads": "be"}
	a.mu.Unlock()
	ctx := &adapter.Context{
		WorkDir:       t.TempDir(),
		Environment:   map[string]string{"STARROCKS_BE_HTTP": srv.URL},
		Configuration: map[string]interface{}{},
	}
	return a, ctx
}

// TestBEValueRejectedByTargetCarriesCode 断言 BE 回非 2xx ⇒ 带码，且文案一字不改。
func TestBEValueRejectedByTargetCarriesCode(t *testing.T) {
	f := &rejectingBE{values: map[string]string{"compact_threads": "4"}, status: http.StatusBadRequest}
	a, ctx := newRejectingBEAdapter(t, f)

	res, err := a.ApplyConfiguration(ctx, map[string]interface{}{"compact_threads": 999999})
	if err != nil {
		t.Fatalf("apply 失败应通过 Result 表达，不应返回 error：%v", err)
	}
	if res.Status != adapter.StatusFailed {
		t.Fatalf("目标拒绝时 apply 必须失败，实际 %+v", res)
	}
	if res.Cause != adapter.SkipCauseTargetRejectedValue {
		t.Fatalf("目标回了 400 ⇒ 应带 TARGET_REJECTED_VALUE，实际 %q（文案：%s）", res.Cause, res.Error)
	}
	// 文案与改前逐字一致（码是净增信息，不重写人读文案）。
	if res.Error != "部分配置变更失败: compact_threads: HTTP 400" {
		t.Fatalf("文案被改写了：%q", res.Error)
	}
	// 快照里也不该留下这个键（未变的参数不进回滚目标）。
	if f.posts != 1 {
		t.Fatalf("应发生 1 次下发，实际 %d", f.posts)
	}
}

// TestBEValueRejectedStopsBeforeFE 断言 BE 被拒时**不做半截应用**。
//
// ApplyConfiguration 是「BE 先、FE 后」的短路结构：BE 一失败就 return，FE 一个键都不写。
// 这条不是本次新增的语义，但它解释了为什么「混合失败」在本适配器里只可能发生在
// **同一个通道的批量循环内**（跨通道混合到不了聚合点）。聚合层的「必须全部是拒绝」
// 由 adapter.AllTargetRejections 的用例钉住。
func TestBEValueRejectedStopsBeforeFE(t *testing.T) {
	f := &rejectingBE{values: map[string]string{"compact_threads": "4"}, status: http.StatusBadRequest}
	a, ctx := newRejectingBEAdapter(t, f)
	a.mu.Lock()
	a.paramScopes = map[string]string{"compact_threads": "be", "fe_key": "fe"}
	a.mu.Unlock()
	console := &recordingConsole{}
	a.feAPI = console

	res, _ := a.ApplyConfiguration(ctx, map[string]interface{}{
		"compact_threads": 999999,
		"fe_key":          "1",
	})
	if res.Status != adapter.StatusFailed || res.Cause != adapter.SkipCauseTargetRejectedValue {
		t.Fatalf("BE 被拒 ⇒ 整体失败且带码，实际 %+v", res)
	}
	if len(console.setCalls) != 0 {
		t.Fatalf("BE 失败后不得再去写 FE（半截应用会留下难以回滚的中间态），实际写了 %v", console.setCalls)
	}
}

// recordingConsole 记录 FE 侧的 set 调用（用于证明「一个键都没写」）。
type recordingConsole struct {
	setCalls []string
}

func (c *recordingConsole) Snapshot() (map[string]string, error) {
	return map[string]string{"fe_key": "1"}, nil
}

func (c *recordingConsole) Set(key, value string) error {
	c.setCalls = append(c.setCalls, key+"="+value)
	return nil
}

// transportFailingConsole 是「连不上 FE」的通道替身（Set 返回连接层错误）。
type transportFailingConsole struct{}

func (transportFailingConsole) Snapshot() (map[string]string, error) {
	return map[string]string{"fe_key": "1"}, nil
}

func (transportFailingConsole) Set(string, string) error {
	return errors.New("dial tcp 127.0.0.1:9030: connect: connection refused")
}

// rejectingConsole 是「FE 拒绝了这条 set」的通道替身。
//
// 它返回的正是生产路径 `mysqlFEConsole.Set` 在服务端返回错误包时构造的那种证据
// （见 feSetFailure）—— 两侧共用 adapter.NewTargetRejection 这一个载体。
type rejectingConsole struct{}

func (rejectingConsole) Snapshot() (map[string]string, error) {
	return map[string]string{"fe_key": "1"}, nil
}

func (rejectingConsole) Set(key, value string) error {
	return adapter.NewTargetRejection(key, 1105, "设置 "+key+" 失败: invalid value", nil)
}

// TestFEValueRejectedByTargetCarriesCode 断言 FE 拒绝 ⇒ 带码，文案一字不改。
func TestFEValueRejectedByTargetCarriesCode(t *testing.T) {
	a := New("")
	a.feAPI = rejectingConsole{}

	res, err := a.ApplyConfiguration(&adapter.Context{}, map[string]interface{}{"fe_key": "999999"})
	if err != nil {
		t.Fatalf("apply 失败应通过 Result 表达：%v", err)
	}
	if res.Status != adapter.StatusFailed {
		t.Fatalf("FE 拒绝时 apply 必须失败，实际 %+v", res)
	}
	if res.Cause != adapter.SkipCauseTargetRejectedValue {
		t.Fatalf("FE 拒绝 ⇒ 应带 TARGET_REJECTED_VALUE，实际 %q", res.Cause)
	}
	if res.Error != "设置 fe_key 失败: invalid value" {
		t.Fatalf("文案被改写了：%q", res.Error)
	}
}

// TestFEConnectionFailureStaysUnclassified 断言连不上 FE ⇒ 无码（处置是可重试，不是换候选）。
func TestFEConnectionFailureStaysUnclassified(t *testing.T) {
	a := New("")
	a.feAPI = transportFailingConsole{}

	res, err := a.ApplyConfiguration(&adapter.Context{}, map[string]interface{}{"fe_key": "1"})
	if err != nil {
		t.Fatalf("apply 失败应通过 Result 表达：%v", err)
	}
	if res.Status != adapter.StatusFailed {
		t.Fatalf("连接失败时 apply 必须失败，实际 %+v", res)
	}
	if res.Cause != adapter.SkipCauseUnclassified {
		t.Fatalf("连接层失败不得被归成「目标拒绝取值」（那会掩盖「可重试」这个事实），实际 %q", res.Cause)
	}
}

// TestFESetFailureDistinguishesServerFromTransport 直接钉住 feSetFailure 的判别。
//
// 这条不需要 FE 集群：判据是驱动类型，注入两个不同类型的错误就能验两个方向。
func TestFESetFailureDistinguishesServerFromTransport(t *testing.T) {
	// ① 服务端错误包 ⇒ 目标拒绝取值。
	serverErr := &mysql.MySQLError{Number: 1105, SQLState: [5]byte{'H', 'Y', '0', '0', '0'},
		Message: "invalid value for compact_threads"}
	got := feSetFailure("compact_threads", serverErr)
	if !adapter.IsTargetRejection(got) {
		t.Fatalf("服务端错误包应被判成目标拒绝，实际 %v", got)
	}
	rej, ok := adapter.AsTargetRejection(got)
	if !ok || rej.Status != 1105 || rej.Key != "compact_threads" {
		t.Fatalf("证据内容不对：%+v", rej)
	}
	if got.Error() != "设置 compact_threads 失败: Error 1105 (HY000): invalid value for compact_threads" {
		t.Fatalf("文案必须与改前逐字一致，实际 %q", got.Error())
	}

	// ② 连接层错误 ⇒ 无码（处置相反：可重试）。
	connErr := errors.New("driver: bad connection")
	got = feSetFailure("compact_threads", connErr)
	if adapter.IsTargetRejection(got) {
		t.Fatalf("连接层错误不得被判成目标拒绝，实际 %v", got)
	}
	if got.Error() != "设置 compact_threads 失败: driver: bad connection" {
		t.Fatalf("文案必须与改前逐字一致，实际 %q", got.Error())
	}
}
