package adapterwiring

// 本文件守 T03 的第一跳：`Manifest.Dependencies` 怎么变成门禁的 `Expected`。
//
// # 为什么这两条边界测试必须存在（架构师 §4.1.2）
//
// 没有它们，那两条说明就只是注释 —— 而「看起来像该阻断」的改动冲动，
// 恰好发生在测试没覆盖的地方。
//
// 两条边界各防一个方向的误读：
//
//	① Describe() 为 nil ⇒ 未声明，不是「没有依赖」，也不是「没法观测」
//	② 声明了但 Adapter 没实现观测接口 ⇒ 能力缺失（UNOBSERVED），不是环境故障（BLOCKED）

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/goadapter"
	"rsi-platform/internal/adapter/starrocks"
)

// liveBEStub 起一个真实 HTTP 服务，模拟 StarRocks BE 的健康端点。
//
// 不能复用 e2e 文件里的 liveAdminStub：那个服务只认 /admin/v2/brokers/health，
// 而 starrocks 探的是 /api/health。用错桩会让「探活失败」伪装成被测行为。
func liveBEStub(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/health" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(`{"status":"OK","version":"3.1.4"}`))
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

// nilManifestAdapter 模拟「Describe() 返回 nil」的 Adapter。
//
// 嵌入 adapter.Adapter 只为满足接口形状：本文件的断言不会调到其他方法
// （调到会 panic，那正是我们想暴露的「不该走到那里」）。
type nilManifestAdapter struct {
	adapter.Adapter
}

// Describe 返回 nil manifest。
func (nilManifestAdapter) Describe() *adapter.Manifest { return nil }

// ObserveDependencies 实现最小观测接口：观测过、确认没有外部依赖。
func (nilManifestAdapter) ObserveDependencies() []adapter.LiveDependencyFact {
	return adapter.NoExternalDependencyFacts()
}

// declaredNoObserverAdapter 模拟「声明了依赖、但完全没实现观测接口」。
type declaredNoObserverAdapter struct {
	adapter.Adapter
}

// Describe 声明一条执行期依赖。
func (declaredNoObserverAdapter) Describe() *adapter.Manifest {
	return &adapter.Manifest{AdapterID: "declared-no-observer", Dependencies: []string{"dep-a"}}
}

// TestSnapshotNilManifestStillCollectsFacts 是边界 ① 的正面断言，**并且钉住顺序**。
//
// Describe() 为 nil（= 未声明）且观测返回零事实 ⇒ **NO_DEPENDENCIES**。
//
// 若实现写成「nil ⇒ 直接返回空 snapshot」，结果会变成 UNOBSERVED ——
// 8 个纯计算 Adapter 会凭空多出一条剥夺资格。
//
// # 这条断言是**顺序敏感**的（不是值敏感）
//
// 同一个「Describe() 为 nil」的输入，在 `CollectLiveFacts` 之后早退与之前早退，
// 当前实现下对 **typed nil** 恰好等价（两条路都得到 Observed=false），
// 所以那种等价变异体杀不掉。本夹具刻意选了「**能观测、但 Describe() 返回 nil**」
// 的形态：一旦 nil 检查被挪到采集之前，`snap.Observed` 就会从 true 变成 false，
// 这条立刻红。
//
// 为什么值得单独钉顺序：将来 `CollectLiveFacts` 对 nil 的处理一变，两个顺序就会分叉，
// 而分叉的后果是纯计算 Adapter 从 NO_DEPENDENCIES 变成 UNOBSERVED（凭空剥夺资格），
// **且没有任何报错**。
func TestSnapshotNilManifestStillCollectsFacts(t *testing.T) {
	snap := adapter.SnapshotDependencies(nilManifestAdapter{})
	if len(snap.Expected) != 0 {
		t.Fatalf("未声明时 Expected 必须为空，实际 %v", snap.Expected)
	}
	if !snap.Observed {
		t.Fatal("nil manifest 不影响观测：Observed 必须来自 CollectLiveFacts，不能从声明推")
	}
	v := adapter.GateDependencies(snap, adapter.DependencyPolicy{})
	if v.Status != adapter.GateNoDependencies {
		t.Fatalf("应 NO_DEPENDENCIES，实际 %s（%s）", v.Status, v.Reason)
	}
	// 否定断言：防止「nil ⇒ Observed=false」这类实现也能过上面的正面断言。
	if v.Status == adapter.GateUnobserved {
		t.Fatal("把「未声明」误判成了「没法观测」（凭空剥夺资格）")
	}
	if len(v.QualificationCodes) != 0 {
		t.Fatalf("纯计算能力不该挂任何资格码: %v", v.QualificationCodes)
	}
}

// TestSnapshotNilAdapterIsSafe 验证 typed nil 与 untyped nil 都不会 panic 或撒谎。
func TestSnapshotNilAdapterIsSafe(t *testing.T) {
	var typedNil *starrocks.Adapter // 接口里装 typed nil 不等于 nil
	cases := []struct {
		name string
		a    adapter.Adapter
	}{
		{"untyped nil", nil},
		{"typed nil", typedNil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			snap := adapter.SnapshotDependencies(c.a)
			if snap.Observed {
				t.Fatal("nil Adapter 不可能观测过")
			}
			if len(snap.Expected) != 0 {
				t.Fatalf("nil Adapter 没有声明: %v", snap.Expected)
			}
			if snap.ProbeScope != adapter.ProbeScopeControlPlane {
				t.Fatalf("观测视角应恒为控制面，实际 %q", snap.ProbeScope)
			}
			v := adapter.GateDependencies(snap, adapter.DependencyPolicy{})
			if v.Status != adapter.GateUnobserved {
				t.Fatalf("nil Adapter ⇒ UNOBSERVED，实际 %s", v.Status)
			}
		})
	}
}

// TestSnapshotDeclaredWithoutObserverIsUnobservedNotBlocked 是边界 ②。
//
// 声明了依赖、但 Adapter 完全没实现观测接口 ⇒ UNOBSERVED + 剥夺资格，**不是 BLOCKED**。
//
// 为什么不能改成 BLOCKED（这条注释比断言更重要）：
//
//	BLOCKED 的语义是「环境问题，可重试」。而这个情形**重试一万次也一样** ——
//	它是 Adapter 的能力缺失，是代码问题。把代码问题伪装成环境故障，
//	排障方向会直接跑偏（去查集群，而真正该改的是 Adapter）。
//
//	让它在严格模式（RequireObservable）下变 BLOCKED 是**调用方立场**，不是缺省：
//	缺省立场是「跑下去，但如实标注没核对」。
func TestSnapshotDeclaredWithoutObserverIsUnobservedNotBlocked(t *testing.T) {
	snap := adapter.SnapshotDependencies(declaredNoObserverAdapter{})
	if len(snap.Expected) != 1 || snap.Expected[0] != "dep-a" {
		t.Fatalf("声明的依赖没被带进 snapshot: %v", snap.Expected)
	}
	if snap.Observed {
		t.Fatal("没实现观测接口只能是 Observed=false（哪怕声明了依赖）")
	}

	v := adapter.GateDependencies(snap, adapter.DependencyPolicy{})
	if v.Status != adapter.GateUnobserved {
		t.Fatalf("能力缺失 ⇒ UNOBSERVED，实际 %s（%s）", v.Status, v.Reason)
	}
	if v.Block {
		t.Fatal("缺省策略不阻断：能力缺失不该表现为「环境不可用」")
	}
	if len(v.QualificationCodes) != 1 || v.QualificationCodes[0] != adapter.QualDependencyUnobserved {
		t.Fatalf("应剥夺资格（没核对过就没有结论）: %v", v.QualificationCodes)
	}

	// 严格模式是调用方显式立场，那时才阻断。
	strict := adapter.GateDependencies(snap, adapter.DependencyPolicy{RequireObservable: true})
	if strict.Status != adapter.GateBlocked || !strict.Block {
		t.Fatalf("严格模式应 BLOCKED，实际 %s Block=%v", strict.Status, strict.Block)
	}
}

// TestSnapshotCarriesManifestDependencies 验证声明真的到达 Expected（正路）。
func TestSnapshotCarriesManifestDependencies(t *testing.T) {
	feAddr := liveTCPStub(t)
	t.Setenv("STARROCKS_BE_HTTP", liveBEStub(t))
	a := starrocks.New("root@tcp(" + feAddr + ")/")

	snap := adapter.SnapshotDependencies(a)
	if snap.ProbeScope != adapter.ProbeScopeControlPlane {
		t.Fatalf("观测视角应恒为控制面，实际 %q", snap.ProbeScope)
	}
	if !snap.Observed {
		t.Fatal("配齐了端点就该观测过")
	}
	if len(snap.Expected) != 2 {
		t.Fatalf("两条声明都应到达 Expected: %v", snap.Expected)
	}
	v := adapter.GateDependencies(snap, adapter.DependencyPolicy{})
	if v.Status != adapter.GatePassed {
		t.Fatalf("声明与观测一致 ⇒ PASSED，实际 %s（%s）", v.Status, v.Reason)
	}
	if len(v.QualificationCodes) != 0 {
		t.Fatalf("一致时不该挂资格码: %v", v.QualificationCodes)
	}
}

// TestSnapshotDoesNotAliasManifestSlice 验证 Expected 是拷贝，不是 manifest 的别名。
//
// Describe() 返回共享指针；若 Expected 直接引用它，判定层任何原地排序/去重
// 都会改到 Adapter 的 manifest 上 —— 判定不该有副作用。
func TestSnapshotDoesNotAliasManifestSlice(t *testing.T) {
	a := starrocks.New("")
	declared := a.Describe().Dependencies
	if len(declared) == 0 {
		t.Fatal("前置条件不成立：该 Adapter 应声明了依赖")
	}
	original := declared[0]

	snap := adapter.SnapshotDependencies(a)
	if len(snap.Expected) == 0 {
		t.Fatal("Expected 应带出声明")
	}
	snap.Expected[0] = "被判定层改掉了"

	if a.Describe().Dependencies[0] != original {
		t.Fatalf("SnapshotDependencies 别名了 manifest 切片：判定层改 Expected 会改到 Adapter 的声明"+
			"（现在 manifest 里是 %q，原值 %q）", a.Describe().Dependencies[0], original)
	}
}

// TestSnapshotPureComputeAdapterIsNoDependencies 覆盖 8 个纯计算 Adapter 的整条链。
func TestSnapshotPureComputeAdapterIsNoDependencies(t *testing.T) {
	snap := adapter.SnapshotDependencies(goadapter.New())
	if len(snap.Expected) != 0 {
		t.Fatalf("纯计算 Adapter 不应声明外部依赖: %v", snap.Expected)
	}
	if !snap.Observed {
		t.Fatal("纯计算 Adapter 必须自报观测过")
	}
	v := adapter.GateDependencies(snap, adapter.DependencyPolicy{})
	if v.Status != adapter.GateNoDependencies {
		t.Fatalf("应 NO_DEPENDENCIES，实际 %s", v.Status)
	}
	if v.Block || len(v.QualificationCodes) != 0 {
		t.Fatalf("不阻断不挂资格（否则 8 个 demo 报告会凭空多噪音）: Block=%v codes=%v",
			v.Block, v.QualificationCodes)
	}
}

// TestSnapshotCollectsBeforeNilCheckOrderIsIntentional 把「先采集、后判 nil」的顺序
// 变成**可执行断言**，而不是只靠注释。
//
// # 为什么需要这条
//
// `SnapshotDependencies` 的实现顺序是：
//
//	live, observed := CollectLiveFacts(a)   // 先采集
//	... isNilObserver(a) 只影响 Expected
//
// 我在变异验证时试图把 `isNilObserver(a)` 提前成早返回（`return DependencySnapshot{ProbeScope: ...}`），
// 结果**测试仍绿**。核下来那是**等价变异体**：`typedNil` 本身就是 nil 指针，
// `CollectLiveFacts` 内部的 isNilObserver 也会判它不可观测，两条路径结果相同。
//
// 但「等价」只在**当前**实现下成立。一旦 `CollectLiveFacts` 将来对 nil 的处理变了
// （例如允许通过某种默认观测器兜底），这两个顺序就会分叉 —— 而分叉的后果是
// 纯计算 Adapter 从 NO_DEPENDENCIES 变成 UNOBSERVED（凭空剥夺资格），
// 且没有任何报错。
//
// 所以这条测试不测「当前值」，而是**测顺序本身**：用一个「能观测、但 Describe() 返回 nil」
// 的 Adapter，断言它的观测结果没有被 nil 检查吞掉。
func TestSnapshotCollectsBeforeNilCheckOrderIsIntentional(t *testing.T) {
	a := nilManifestAdapter{}
	snap := adapter.SnapshotDependencies(a)

	// Describe() 返回 nil ⇒ 未声明
	if len(snap.Expected) != 0 {
		t.Fatalf("Describe()==nil 应视为未声明，实际 %v", snap.Expected)
	}
	// 但观测必须仍然执行过 —— 这是「先采集、后判 nil」的唯一可观测证据
	if !snap.Observed {
		t.Fatal("Describe()==nil 时观测被吞掉了：说明 nil 检查排在了采集之前。" +
			"后果是纯计算 Adapter 会从 NO_DEPENDENCIES 变成 UNOBSERVED（凭空剥夺资格）")
	}
}
