package adapterwiring

import (
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/goadapter"
	"rsi-platform/internal/adapter/jsadapter"
)

// TestBuiltinAdaptersDeclarePracticalEffects 守住「内置 Adapter 真的填了值」。
//
// 只加字段不填值是本次改动最容易发生的退化：字段在、链路通，但没有任何 Adapter
// 声明，于是行为与改之前完全一样，而代码看起来「已经支持配置了」。
// 这里对 go/js 两个内置 Adapter 断言「每个指标都声明了非零阈值」，
// 把它们从「支持但没人用」拉回「真的在用」。
func TestBuiltinAdaptersDeclarePracticalEffects(t *testing.T) {
	cases := map[string][]adapter.MetricSchema{
		"goadapter": goadapter.New().Describe().MetricSchemas,
		"jsadapter": jsadapter.New().Describe().MetricSchemas,
	}
	for name, schemas := range cases {
		if len(schemas) == 0 {
			t.Fatalf("%s 没有指标声明", name)
		}
		got := (&adapter.Manifest{MetricSchemas: schemas}).PracticalEffects()
		for _, s := range schemas {
			if got[s.Name] <= 0 {
				t.Errorf("%s 的指标 %s 没有声明 practical_effect_threshold（值为 %v）—— "+
					"新增的配置项必须真的被用上，否则等于没加", name, s.Name, s.PracticalEffectThreshold)
			}
		}
	}
}
