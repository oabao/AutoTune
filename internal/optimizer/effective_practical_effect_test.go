package optimizer

import (
	"reflect"
	"strings"
	"testing"
)

// 本文件守住「生效门槛（含平台缺省）可被完整记录、可被钉住、来源可被说清」这三件事。
//
// 为什么是这三件：回放工件里存的、报告里展示的就是这份「生效门槛」，而它必须与
// 判定时用的逐字一致；一旦两者分叉，报告会自证一个平台没做过的判定。

// TestEffectivePracticalEffects 钉住「生效门槛 = 已记录值 ∪ 未记录指标的平台缺省」。
func TestEffectivePracticalEffects(t *testing.T) {
	t.Run("已声明的用声明值，未声明的补平台缺省", func(t *testing.T) {
		g := &Goal{
			Minimize:         []string{"cpu_seconds", "latency_ms"},
			MaxExperiments:   1,
			PracticalEffects: map[string]float64{"cpu_seconds": 0.2},
		}
		got := g.EffectivePracticalEffects()
		want := map[string]float64{"cpu_seconds": 0.2, "latency_ms": defaultPracticalEffect}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("生效门槛 = %v，期望 %v", got, want)
		}
	})

	t.Run("声明了但不在 Minimize 里的指标也要记录", func(t *testing.T) {
		g := &Goal{
			Minimize:         []string{"cpu_seconds"},
			PracticalEffects: map[string]float64{"cpu_seconds": 0.1, "throughput": 0.2},
		}
		got := g.EffectivePracticalEffects()
		if got["throughput"] != 0.2 {
			t.Errorf("声明但未参与判定的指标也要进记录（事件流会报它），实际 %v", got)
		}
	})

	t.Run("非法值与空指标名不进记录", func(t *testing.T) {
		g := &Goal{
			Minimize:         []string{"", "cpu_seconds"},
			PracticalEffects: map[string]float64{"cpu_seconds": 0.1, "bad": -1, "": 0.3},
		}
		got := g.EffectivePracticalEffects()
		want := map[string]float64{"cpu_seconds": 0.1}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("生效门槛 = %v，期望 %v（负数与空名都是非法输入）", got, want)
		}
	})

	t.Run("nil Goal 返回 nil", func(t *testing.T) {
		var g *Goal
		if got := g.EffectivePracticalEffects(); got != nil {
			t.Errorf("nil Goal 应返回 nil，实际 %v", got)
		}
	})
}

// TestEffectivePracticalEffectsMatchesJudgeResolution 守住「记录的门槛」与「判定用的门槛」一致。
//
// 这条是关键：EffectivePracticalEffects 与 practicalEffectFor 是两份独立实现，
// 一份给报告/工件，一份给判定。它们一旦分叉，报告会写「按 20% 判的」而实际按 5% 判，
// 属于最难发现的谎报（两者单独看都「看起来对」）。
func TestEffectivePracticalEffectsMatchesJudgeResolution(t *testing.T) {
	g := &Goal{
		Minimize:         []string{"cpu_seconds", "latency_ms", "memory_bytes"},
		PracticalEffects: map[string]float64{"cpu_seconds": 0.2, "zero": 0},
	}
	effective := g.EffectivePracticalEffects()
	for _, m := range g.Minimize {
		judged := g.practicalEffectFor(m)
		recorded, ok := effective[m]
		if !ok {
			t.Errorf("指标 %s 在判定里有门槛 %.4f，却没有被记录进生效门槛表", m, judged.Threshold)
			continue
		}
		if recorded != judged.Threshold {
			t.Errorf("指标 %s：记录 %.6f ≠ 判定 %.6f —— 报告与判定用的不是同一个数",
				m, recorded, judged.Threshold)
		}
	}
}

// TestWithPracticalEffectsFromMarksReplayOrigin 守住回放路径的「来源」标注。
//
// 破坏方式：删掉 practicalEffectFor 里的 OriginOverride 传递（或 WithPracticalEffectsFrom
// 里不写 practicalEffectOrigin）⇒ reason 会退回「指标声明」，子断言红。
func TestWithPracticalEffectsFromMarksReplayOrigin(t *testing.T) {
	pinned := map[string]float64{"cpu_seconds": 0.5}
	g := (&Goal{Minimize: []string{"cpu_seconds"}, MaxExperiments: 1}).WithPracticalEffectsFrom(pinned, OriginReplayArtifact)

	pe := g.practicalEffectFor("cpu_seconds")
	if pe.Threshold != 0.5 {
		t.Fatalf("钉住的门槛 = %.4f，期望 0.5", pe.Threshold)
	}
	desc := pe.describe()
	if !strings.Contains(desc, OriginReplayArtifact) {
		t.Errorf("回放门槛的来源必须写成「%s」，实际说明：%s", OriginReplayArtifact, desc)
	}
	if strings.Contains(desc, OriginAdapterManifest) {
		t.Errorf("回放门槛不能被标成「%s」—— 改今天的 Adapter 不会改变历史判定：%s",
			OriginAdapterManifest, desc)
	}

	// 未钉住的指标仍然如实标「平台缺省」（不因为同一份 goal 里别的指标来自工件而串味）。
	def := g.practicalEffectFor("latency_ms")
	if !strings.Contains(def.describe(), OriginPlatformDefault) {
		t.Errorf("未记录的指标应标「%s」，实际：%s", OriginPlatformDefault, def.describe())
	}
}

// TestWithPracticalEffectsKeepsDefaultOrigin 守住「不带来源的调用路径行为不变」。
func TestWithPracticalEffectsKeepsDefaultOrigin(t *testing.T) {
	g := (&Goal{Minimize: []string{"cpu_seconds"}, MaxExperiments: 1}).
		WithPracticalEffects(map[string]float64{"cpu_seconds": 0.2})
	desc := g.practicalEffectFor("cpu_seconds").describe()
	if !strings.Contains(desc, OriginAdapterManifest) {
		t.Errorf("在线路径（不带 origin）必须仍标「%s」，实际：%s", OriginAdapterManifest, desc)
	}
	if strings.Contains(desc, OriginReplayArtifact) {
		t.Errorf("在线路径不能出现回放来源：%s", desc)
	}
}

// TestPracticalEffectsSummaryFrom 守住带来源的事件文案。
//
// 破坏方式：让 PracticalEffectsSummaryFrom 忽略 origin（永远走旧文案）⇒
// 「来源」与「未记录的指标」两条子断言红。
func TestPracticalEffectsSummaryFrom(t *testing.T) {
	recorded := map[string]float64{"memory_bytes": 0.5, "cpu_seconds": 0.1}

	t.Run("空 origin 与旧文案逐字一致", func(t *testing.T) {
		if got, want := PracticalEffectsSummaryFrom(recorded, ""), PracticalEffectsSummary(recorded); got != want {
			t.Fatalf("origin 为空时必须与 PracticalEffectsSummary 一致：\n得到 %q\n期望 %q", got, want)
		}
	})

	t.Run("非空 origin 写明来源与「未记录」措辞", func(t *testing.T) {
		got := PracticalEffectsSummaryFrom(recorded, OriginReplayArtifact)
		for _, want := range []string{"来源：" + OriginReplayArtifact, "cpu_seconds=10%", "memory_bytes=50%", "未记录的指标回落平台缺省"} {
			if !strings.Contains(got, want) {
				t.Errorf("文案缺少 %q：%s", want, got)
			}
		}
		if strings.Contains(got, "其余指标使用平台缺省") {
			t.Errorf("回放读的是历史快照，不能说「其余指标」：%s", got)
		}
	})

	t.Run("工件没记录任何指标时如实说清", func(t *testing.T) {
		got := PracticalEffectsSummaryFrom(nil, OriginReplayArtifact)
		if !strings.Contains(got, OriginReplayArtifact) || !strings.Contains(got, "全部回落平台缺省") {
			t.Errorf("工件无记录时必须说清「来源为空 + 回落缺省」，实际：%s", got)
		}
	})
}
