package global

import "sort"

// InterferenceKey 是干扰矩阵键（源程序 × 目标程序 × 资源维度，D11 §6.3）。
type InterferenceKey struct {
	Source string
	Target string
	Dim    ResourceDim
}

// InterferenceMatrix 是干扰矩阵 I[i][j][r]（D11 §6.3）。
type InterferenceMatrix map[InterferenceKey]float64

// Interference 是识别出的资源干扰关系。
type Interference struct {
	Source string      `json:"source"`
	Target string      `json:"target"`
	Dim    ResourceDim `json:"dim"`
	Score  float64     `json:"score"`
}

// DetectInterference 识别超过阈值的资源干扰（D11 §6.3，MVP 规则/实验模拟）。
func DetectInterference(matrix InterferenceMatrix, threshold float64) []Interference {
	var out []Interference
	for k, score := range matrix {
		if score >= threshold {
			out = append(out, Interference{Source: k.Source, Target: k.Target, Dim: k.Dim, Score: score})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Source != out[j].Source {
			return out[i].Source < out[j].Source
		}
		if out[i].Target != out[j].Target {
			return out[i].Target < out[j].Target
		}
		return out[i].Dim < out[j].Dim
	})
	return out
}
