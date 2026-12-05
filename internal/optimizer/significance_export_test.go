package optimizer

import (
	"math"
	"testing"
)

// 本文件测试 CompareDistributions —— 暴露给控制面的统计比较入口。
//
// 它最容易出的错是「漏填 SD」：crossValidate 用 base.SD==0 && cand.SD==0
// 判零方差，漏填时两组 SD 都是 0，任何输入都被判成无法判定，
// 而原因文本会写成「采样值完全相同」——与事实不符，排查时彻底误导。
// 因此这里的第一个测试就是「明显不同的两组必须有结论」。

func TestCompareDistributionsDistinguishesClearDifference(t *testing.T) {
	base := []float64{98, 103, 99, 102, 100, 97, 101}
	cand := []float64{78, 83, 79, 81, 80, 77, 82}

	sig := CompareDistributions(base, cand)
	if !sig.Decided {
		t.Fatalf("明显不同的两组被判无法判定（很可能漏填 SD）: %s", sig.Reason)
	}
	if !sig.Significant {
		t.Fatalf("明显不同的两组判不显著: %s", sig.Reason)
	}
	if sig.Diff >= 0 {
		t.Fatalf("均值差方向错（cand - base 应为负）: %v", sig.Diff)
	}
}

func TestCompareDistributionsSameDataNotSignificant(t *testing.T) {
	s := []float64{100, 140, 80, 160, 100, 130, 90, 150}
	sig := CompareDistributions(s, s)
	if sig.Significant {
		t.Fatalf("同一组数据被判显著: %s", sig.Reason)
	}
}

// TestCompareDistributionsZeroVarianceFlagged 验证两侧真为常数时如实标注。
func TestCompareDistributionsZeroVarianceFlagged(t *testing.T) {
	sig := CompareDistributions([]float64{100, 100, 100}, []float64{120, 120, 120})
	if sig.Decided {
		t.Fatal("两侧零方差不应给出结论")
	}
	if !sig.ZeroVariance {
		t.Fatalf("未标注 ZeroVariance: %s", sig.Reason)
	}
}

// TestCompareDistributionsInsufficientSamples 验证样本不足判无法判定。
func TestCompareDistributionsInsufficientSamples(t *testing.T) {
	sig := CompareDistributions([]float64{100}, []float64{120})
	if sig.Decided {
		t.Fatal("单样本不应给出结论")
	}
	if sig.ZeroVariance {
		t.Fatal("样本不足不该被标成 ZeroVariance（两种处境不同）")
	}
}

// TestNewSampleGroupUsesSampleSD 验证 SD 用 n-1 分母。
//
// n=3 时样本 SD 与总体 SD 差 22%，混用会让 p 值系统性偏小。
func TestNewSampleGroupUsesSampleSD(t *testing.T) {
	g := newSampleGroup("x", []float64{1, 2, 3})
	// 样本 SD = sqrt(((1-2)^2+(2-2)^2+(3-2)^2)/2) = sqrt(2/2) = 1
	if math.Abs(g.SD-1.0) > 1e-9 {
		t.Fatalf("样本标准差算错: %v（n-1 分母应为 1，n 分母为 %v）",
			g.SD, math.Sqrt(2.0/3.0))
	}
	if g.N != 3 || g.Mean != 2 {
		t.Fatalf("N/Mean 不对: %d / %v", g.N, g.Mean)
	}
}
