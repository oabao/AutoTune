package controlplane

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"rsi-platform/internal/meta"
	"rsi-platform/internal/model"
	"rsi-platform/internal/replay"
	"rsi-platform/internal/store"
)

// 本文件守住「回放降级必须上到 Meta 迭代结果、并落进迭代历史」这条线。
//
// # 为什么这条线值得单独一组用例
//
// 回放降级（老工件没记录生效门槛 → 回落当前 Adapter 声明）**不阻断任何流程**：
// 回放照常跑完、对比照常给出结论、甚至照样 Promoted=true。所以它是一类
// 「全绿但是错的」失效：用户看到「已晋级 ACTIVE」，实际上这次的对比是
// 「用今天的手册重跑一遍」得出的，不能当历史复现用。
//
// 上一轮只把它写进了服务日志（`[回放] task=... `）。日志是运维的出口，不是用户的
// 出口 —— 用户在界面上永远看不到。本组用例把这个出口焊在结果与落库两层上：
//   1. 结果层：MetaIterationResult.ReplayNotices（前端直接展示，带任务号、已去重）；
//   2. 历史层：meta_iterations.replay_notices 列（重启后仍能查到当时降级过）。

// newActiveSearchRegistry 构造一个「线上已有 ACTIVE search_algorithm」的策略注册表。
//
// 这个前提决定测试走哪条分支：有 ACTIVE 基线时 runShadowReplay 会把**每个任务回放两次**
// （当前策略一次、候选策略一次），两遍产出的回落说明逐字相同 —— 这正是需要去重的
// 真实场景（真实环境里 search_algorithm 一旦晋级过就长期有 ACTIVE）。
func newActiveSearchRegistry(t *testing.T) *meta.Registry {
	t.Helper()
	id := string(meta.StrategySearchAlgorithm)
	reg := meta.NewRegistry()
	if err := reg.Register(&meta.Strategy{
		ID:     id,
		Type:   meta.StrategySearchAlgorithm,
		Config: map[string]interface{}{"algo": "grid"},
		Status: meta.StrategyActive,
	}); err != nil {
		t.Fatalf("注册 ACTIVE 基线策略失败: %v", err)
	}
	if reg.GetActive(id) == nil {
		t.Fatal("基线策略未生效（测试前提未建立，后续去重断言会失去意义）")
	}
	return reg
}

// TestReplayNoticesOfDedupesAndPrefixesTaskID 守住汇总函数的两件事：
// 带任务号、同一条说明重复 N 次只留一条。
//
// 破坏方式：
//   - 删掉 `seen` 去重判断 ⇒ 断言「应得 2 条」红（实际 4 条）；
//   - 删掉 `replayNoticeTaskPrefix + taskID` 前缀 ⇒ 前缀断言红；
//   - 删掉 `sort.Strings` ⇒ 顺序断言红（map 顺序不定，等同随机红灯）。
func TestReplayNoticesOfDedupesAndPrefixesTaskID(t *testing.T) {
	const notice = "工件未记录生效门槛（practical_effects 缺失）：已回落当前 Adapter go-adapter@1.0.0 的指标声明重新解算"

	got := replayNoticesOf([]*replay.ReplayResult{
		{TaskID: "task-b", Notices: []string{notice}},
		{TaskID: "task-a", Notices: []string{notice}},
		// 同一个任务被回放两次（当前 + 候选）⇒ 同一句说明出现两次，必须去重。
		{TaskID: "task-a", Notices: []string{notice}},
		nil,                                     // 防御：nil 结果不应 panic
		{TaskID: "task-c"},                      // 未降级的任务不产出任何条目
		{TaskID: "", Notices: []string{notice}}, // 任务号缺失仍要如实上报
	})

	want := []string{
		"回放任务 task-a：" + notice,
		"回放任务 task-b：" + notice,
		// 字节序排序：全角「（」排在 ASCII 之后，缺任务号这条落在末尾。
		"回放任务 （任务号缺失）：" + notice,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("汇总结果不符：\nwant %v\n got %v\n"+
			"（4 条同文说明若变成 4 条以上说明没去重；任务号缺失那条若消失说明降级被静默掉了）", want, got)
	}

	// 无降级时必须是 nil 而不是空切片：落库/序列化都靠 nil 表达「这一轮没降级」。
	if out := replayNoticesOf(nil); out != nil {
		t.Errorf("无结果时应为 nil，实际 %v", out)
	}
	if out := replayNoticesOf([]*replay.ReplayResult{{TaskID: "task-ok"}}); out != nil {
		t.Errorf("无降级的任务不应产出条目，实际 %v", out)
	}
}

// TestRunIterationSurfacesReplayNotices 是接线守卫本体：回放降级必须出现在迭代结果里。
//
// 破坏方式：
//   - 删掉 meta.go 里 `result.ReplayNotices = replayNotices` ⇒ 长度断言红（实际 0 条，
//     报错原文会指出「降级被静默掉了」）；
//   - 删掉 replayNoticesOf 的去重 ⇒ 长度断言红（实际 4 条：2 任务 × 当前/候选）；
//   - `runShadowReplay` 只收候选侧结果 ⇒ 本用例仍绿（当前侧同文已被去重覆盖），
//     故另有 TestReplayNoticesOfDedupesAndPrefixesTaskID 覆盖两侧合并逻辑。
func TestRunIterationSurfacesReplayNotices(t *testing.T) {
	reg := newActiveSearchRegistry(t)
	rec := replay.NewRecorder(nil)
	// 两份「老工件」：captureGoDemoArtifact 不写 PracticalEffects（= 该字段引入前采集的形态）。
	captureGoDemoArtifact(t, rec, "task-a")
	captureGoDemoArtifact(t, rec, "task-b")

	svc := newMetaTestService(t,
		newTestResolver(t, `{"type":"search_algorithm","config":{"algo":"grid"},"rationale":"grid"}`),
		reg, rec)

	res, err := svc.RunIteration(context.Background())
	if err != nil {
		t.Fatalf("RunIteration 失败: %v", err)
	}
	if res.ReplayCount != 2 {
		t.Fatalf("应回放 2 个任务，实际 ReplayCount=%d", res.ReplayCount)
	}
	if len(res.ReplayNotices) != 2 {
		t.Fatalf("2 个任务各回落一次、去重后应得 2 条说明，实际 %d 条：%v\n"+
			"4 条 = 没去重（当前/候选各回放一次产出了重复说明）；0 条 = 降级被静默掉了（用户会在界面上看到「已晋级」却不知道结论不可复现）",
			len(res.ReplayNotices), res.ReplayNotices)
	}
	for i, taskID := range []string{"task-a", "task-b"} {
		got := res.ReplayNotices[i]
		if !strings.HasPrefix(got, "回放任务 "+taskID+"：") {
			t.Errorf("第 %d 条应以「回放任务 %s：」开头（任务号是用户回去补采工件的唯一线索），实际 %q",
				i, taskID, got)
		}
		// 降级后果必须让人看懂：缺了什么 + 用了什么替代 + 后果是什么。
		for _, want := range []string{"未记录生效门槛", "回落当前 Adapter", "可重跑"} {
			if !strings.Contains(got, want) {
				t.Errorf("降级说明缺少 %q：%s", want, got)
			}
		}
	}
}

// TestApplyMetaResultToRowCarriesReplayNotices 守住落库映射：结果 → 待写行。
//
// 破坏方式：删掉 applyMetaResultToRow 里的 `row.ReplayNotices = ...` ⇒ 三条断言红
// （长度/深拷贝/无降级为 nil）。
func TestApplyMetaResultToRowCarriesReplayNotices(t *testing.T) {
	started := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	notices := []string{
		"回放任务 task-a：工件未记录生效门槛（practical_effects 缺失）：已回落当前 Adapter go-adapter@1.0.0 的指标声明重新解算",
		"回放任务 task-b：同上",
	}
	res := &MetaIterationResult{
		StrategyType:  "search_algorithm",
		ReplayCount:   2,
		ReplayNotices: notices,
	}

	row := model.NewMetaIteration("manual", started)
	applyMetaResultToRow(row, res)

	if len(row.ReplayNotices) != 2 {
		t.Fatalf("待落库行应带上 2 条回放降级说明，实际 %v —— "+
			"漏了它，重启后历史里就只剩一个「已晋级」的结论，没人知道它不可复现", row.ReplayNotices)
	}
	if row.ReplayCount != 2 {
		t.Errorf("ReplayCount 应一并平移，实际 %d", row.ReplayCount)
	}

	// 历史留档不能被后续改写污染（结果对象会继续被前端 DTO 使用）。
	res.ReplayNotices[0] = "被改写"
	if row.ReplayNotices[0] == "被改写" {
		t.Error("待落库行应持有独立副本，实际被结果侧改写污染")
	}

	// 没降级的轮次保持 nil（老记录形态，jsonb 上为 null，读出为 nil）。
	plain := model.NewMetaIteration("manual", started)
	applyMetaResultToRow(plain, &MetaIterationResult{StrategyType: "prompt", ReplayCount: 0})
	if plain.ReplayNotices != nil {
		t.Errorf("无降级时应保持 nil，实际 %v", plain.ReplayNotices)
	}

	// result 为 nil（收集历史就失败的那一轮）不得 panic，也不得写半截字段。
	empty := model.NewMetaIteration("manual", started)
	applyMetaResultToRow(empty, nil)
	if len(empty.ReplayNotices) != 0 || empty.StrategyType != "" {
		t.Errorf("nil 结果不应写入任何字段，实际 %+v", empty)
	}
}

// TestMetaIterationReplayNoticesPersistRoundTrip 守住「列真的建出来且读写一致」。
//
// 破坏方式：
//   - 删掉 model.MetaIteration.ReplayNotices 字段 / 去掉 gorm tag ⇒ 编译失败或读回为空 ⇒ 红；
//   - 把 FieldType 写成 text 而值是 JSON 数组 ⇒ 读回解析失败 ⇒ 红；
//   - 删掉 applyMetaResultToRow 的赋值 ⇒ 本用例构造的行仍会带值（直接赋值），
//     故本用例只管列与序列化，映射由上一个用例守。
func TestMetaIterationReplayNoticesPersistRoundTrip(t *testing.T) {
	db, err := store.Open(store.TestDSNControlPlane)
	if err != nil {
		t.Skipf("PostgreSQL 未就绪，跳过: %v", err)
	}
	// AutoMigrate 必须能补出 replay_notices 列（老库升级路径）。
	if err := store.Migrate(db); err != nil {
		t.Fatalf("Migrate 失败（replay_notices 列未建出）: %v", err)
	}
	if err := store.ResetDB(db); err != nil {
		t.Fatalf("ResetDB 失败: %v", err)
	}
	p := NewPersister(store.NewRepository(db))

	started := time.Now().UTC().Truncate(time.Millisecond)
	notices := []string{
		"回放任务 task-a：工件未记录生效门槛（practical_effects 缺失）：已回落当前 Adapter go-adapter@1.0.0 的指标声明重新解算 —— 本次结论的「可复现」保证降级为「可重跑」",
		"回放任务 task-b：同上",
	}
	row := model.NewMetaIteration("manual", started)
	row.FinishedAt = started.Add(time.Second)
	row.ReplayNotices = notices
	if err := p.CreateMetaIteration(row); err != nil {
		t.Fatalf("落库失败（jsonb 列缺失或序列化失败）: %v", err)
	}

	// 无降级的行也必须能写：nil 应落成 jsonb null，而不是写失败或落成 "[]"。
	plain := model.NewMetaIteration("manual", started.Add(time.Minute))
	plain.FinishedAt = plain.StartedAt
	if err := p.CreateMetaIteration(plain); err != nil {
		t.Fatalf("无降级行落库失败（nil 切片不应导致写入异常）: %v", err)
	}

	rows, err := p.ListMetaIterations(10)
	if err != nil {
		t.Fatalf("ListMetaIterations 失败: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("应落库 2 条，实际 %d", len(rows))
	}
	// 按 started_at 倒序：rows[0] 是 plain，rows[1] 是带降级说明的那条。
	if !reflect.DeepEqual(rows[1].ReplayNotices, notices) {
		t.Fatalf("读回的回放降级说明与写入不一致：\nwant %v\n got %v", notices, rows[1].ReplayNotices)
	}
	if rows[0].ReplayNotices != nil {
		t.Errorf("无降级的迭代记录读回应为 nil（向后兼容），实际 %v", rows[0].ReplayNotices)
	}
}

// TestRunIterationPersistsReplayNotices 是端到端闭环：回放降级 → 结果 → 迭代历史行。
//
// 为什么在「映射用例 + 列用例」之上还要一条：那两条各自都能绿着而链子断掉 ——
// 只要 RunIteration 没把 notices 放进结果，用户界面上依旧是「已晋级」的干净结论，
// 而库里的列建得再好也是空的。这条用例从 RunIteration 一路读到 DB 行。
//
// 破坏方式：
//   - 删掉 RunIteration 里 `result.ReplayNotices = replayNotices` ⇒ 红；
//   - 删掉 applyMetaResultToRow 里的 ReplayNotices 赋值 ⇒ 红；
//   - 只在结果里加字段、不落库（跳过 CreateMetaIteration 的该列）⇒ 红。
func TestRunIterationPersistsReplayNotices(t *testing.T) {
	db, err := store.Open(store.TestDSNControlPlane)
	if err != nil {
		t.Skipf("PostgreSQL 未就绪，跳过: %v", err)
	}
	if err := store.Migrate(db); err != nil {
		t.Fatalf("Migrate 失败: %v", err)
	}
	if err := store.ResetDB(db); err != nil {
		t.Fatalf("ResetDB 失败: %v", err)
	}
	repo := store.NewRepository(db)

	reg := newActiveSearchRegistry(t)
	rec := replay.NewRecorder(nil)
	captureGoDemoArtifact(t, rec, "task-a")
	captureGoDemoArtifact(t, rec, "task-b")

	svc := NewMetaService(NewPersister(repo),
		newTestResolver(t, `{"type":"search_algorithm","config":{"algo":"grid"},"rationale":"grid"}`),
		reg, newMetaTestPrograms(t), rec,
		replay.NewReplayExecutor(replay.ExecutorOpts{}), replay.NewShadowEvaluator())

	res, err := svc.RunIteration(context.Background())
	if err != nil {
		t.Fatalf("RunIteration 失败: %v", err)
	}
	if len(res.ReplayNotices) != 2 {
		t.Fatalf("本轮应有 2 条回放降级说明，实际 %v", res.ReplayNotices)
	}

	rows, err := repo.ListMetaIterations(1)
	if err != nil {
		t.Fatalf("ListMetaIterations 失败: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("应落库 1 条迭代记录，实际 %d", len(rows))
	}
	if !reflect.DeepEqual(rows[0].ReplayNotices, res.ReplayNotices) {
		t.Fatalf("迭代历史里的回放降级说明与本次结果不一致：\nDB  %v\n结果 %v\n"+
			"（DB 为空 = 只把降级放进了响应，没进历史；重启后这条降级就查不到了）",
			rows[0].ReplayNotices, res.ReplayNotices)
	}
}

// TestReplayNoticesJSONBackwardCompatible 守住前后端契约与老记录兼容。
//
// 破坏方式：去掉 `omitempty` ⇒ 第一条断言红（无降级时也会冒出 `"replay_notices":null`，
// 老调用方拿到的 JSON 与改造前不再逐字一致）。
func TestReplayNoticesJSONBackwardCompatible(t *testing.T) {
	// 1. 无降级时载荷里不出现该键。
	b, err := json.Marshal(&MetaIterationResult{StrategyType: "search_algorithm", ReplayCount: 2})
	if err != nil {
		t.Fatalf("序列化失败: %v", err)
	}
	if strings.Contains(string(b), "replay_notices") {
		t.Errorf("无降级时不应出现 replay_notices（omitempty 是向后兼容的前提）：%s", b)
	}

	// 2. 老迭代记录的 JSON（没有该键）读出来是 nil，不是空切片。
	var legacy MetaIterationResult
	if err := json.Unmarshal([]byte(`{"history_count":3,"strategy_type":"prompt","promoted":false,"version":1}`), &legacy); err != nil {
		t.Fatalf("老格式反序列化失败（破坏向后兼容）: %v", err)
	}
	if legacy.ReplayNotices != nil {
		t.Errorf("老记录不应凭空得到 replay_notices，实际 %v", legacy.ReplayNotices)
	}

	// 3. /meta/iterations 直接返回 model 行，同样要兼容。
	var legacyRow model.MetaIteration
	if err := json.Unmarshal([]byte(`{"id":"metait_1","replay_count":2}`), &legacyRow); err != nil {
		t.Fatalf("老迭代行反序列化失败: %v", err)
	}
	if legacyRow.ReplayNotices != nil {
		t.Errorf("老迭代行不应凭空得到 replay_notices，实际 %v", legacyRow.ReplayNotices)
	}
	emptyRow, err := json.Marshal(&model.MetaIteration{})
	if err != nil {
		t.Fatalf("迭代行序列化失败: %v", err)
	}
	if strings.Contains(string(emptyRow), "replay_notices") {
		t.Errorf("无降级的迭代行不应出现 replay_notices：%s", emptyRow)
	}

	// 4. 有值时必须能被前端原样解析出来（键名与 TS 类型一致）。
	var withNotices MetaIterationResult
	if err := json.Unmarshal([]byte(`{"replay_notices":["回放任务 t：工件未记录生效门槛"]}`), &withNotices); err != nil {
		t.Fatalf("带降级说明的结果反序列化失败: %v", err)
	}
	if len(withNotices.ReplayNotices) != 1 || !strings.Contains(withNotices.ReplayNotices[0], "未记录生效门槛") {
		t.Errorf("replay_notices 解析结果不符: %v", withNotices.ReplayNotices)
	}
}
