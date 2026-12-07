package adapterwiring

import (
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/goadapter"
)

// 本文件守住「内置 Adapter 的门槛必须高于**最差一次**实测噪声带」这条不变量。
//
// # 为什么值得单独立一条测试
//
// 门槛是比例数字，写错（调低）不会让任何东西崩：报告照常产出、候选照常分类，
// 只是「小于噪声的差别」被当成有实际意义 —— 判定开始拿噪声盖章，而报告里
// 看不出任何异常。上一轮 goadapter 的 memory_bytes 就是这么错的：定 0.35，
// 而两次实测的 rel_sd 是 30.4% / 42.5%（0.35 落在噪声带**之内**）。
//
// 所以这里把「实测值」写成常量、把「必须高于实测值」写成断言：
// 谁再把它调回一个低于噪声的数字，这条测试立刻红。

// goDemoMeasuredRelSD 是 go-demo 的实测轮间相对标准差（两次独立实测，取更差的一次）。
//
// 数据来源：只跑程序本体（`go-demo --size=1000000`），不含容器与发压客户端。
//   - n=10：throughput 18.5% / latency_ms 17.5% / cpu_seconds 8.8% / memory_bytes 30.4%
//   - n=5 ：throughput 17.1% / latency_ms 18.5% / memory_bytes 42.5%
//
// 两次都记下来是刻意的：只看第一轮会低估 memory_bytes（它的噪声带随样本量放大），
// 而「取最差一次」正是这条不变量要保证的事。
var goDemoMeasuredRelSD = map[string]float64{
	"throughput":   0.185, // n=10
	"latency_ms":   0.185, // n=10 17.5% / n=5 18.5%，取更差
	"cpu_seconds":  0.088, // n=10（唯一一轮实测）
	"memory_bytes": 0.425, // n=5（n=10 是 30.4%，取更差）
}

// TestGoAdapterThresholdsExceedWorstMeasuredNoise 断言每个指标的门槛都**高于**最差实测噪声。
//
// 破坏方式：把 memory_bytes 从 0.50 改回 0.35 ⇒ 第一条子断言红（0.35 < 0.425）。
func TestGoAdapterThresholdsExceedWorstMeasuredNoise(t *testing.T) {
	declared := (&adapter.Manifest{MetricSchemas: goadapter.New().Describe().MetricSchemas}).PracticalEffects()
	if len(declared) == 0 {
		t.Fatal("goadapter 没有声明任何指标门槛")
	}

	for metric, relSD := range goDemoMeasuredRelSD {
		got, ok := declared[metric]
		if !ok {
			t.Errorf("goadapter 未为 %s 声明门槛（实测噪声带 %.1f%%）—— 未声明会回落 5%% 平台缺省，"+
				"那是一个**低于噪声带**的数字", metric, relSD*100)
			continue
		}
		if got <= relSD {
			t.Errorf("goadapter 的 %s 门槛 %.4f（%.1f%%）不高于最差实测噪声带 %.4f（%.1f%%）："+
				"低于噪声的门槛会把噪声判成「有实际意义的变化」",
				metric, got, got*100, relSD, relSD*100)
		}
	}
}

// TestGoAdapterMemoryBytesThresholdIsFiftyPercent 钉住客户拍板的具体取值（50%）。
//
// 为什么还要钉具体数字（上一条已经保证了「高于噪声」）：memory_bytes 的实测噪声带
// 在 42.5%，「45% 以上」都满足上一条，但 45% / 50% / 60% 在业务上是三个不同的承诺
// （漏报 vs 误报的取舍）。客户已拍板 50%，这里把它钉住，避免有人在「优化数字」时
// 悄悄挪动这个决定。
func TestGoAdapterMemoryBytesThresholdIsFiftyPercent(t *testing.T) {
	const want = 0.50
	got := (&adapter.Manifest{MetricSchemas: goadapter.New().Describe().MetricSchemas}).PracticalEffects()["memory_bytes"]
	if got != want {
		t.Fatalf("goadapter 的 memory_bytes 门槛 = %.4f，期望 %.4f（客户拍板：必须高于最差实测噪声带 42.5%%）",
			got, want)
	}
}
