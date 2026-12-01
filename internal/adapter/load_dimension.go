package adapter

import (
	"fmt"
	"strings"
)

// LoadDimension 描述一个可变的负载维度（领域无关的参数化容器）。
//
// 平台不解释维度的业务含义：维度只是「名字 + 候选字符串取值」的容器，
// 取值如何翻译成实际压测参数，完全由 Adapter 负责。这样 RSI Core 不必为
// 每一种新的程序类型新增代码，新增程序只需在 Manifest 里声明维度即可。
type LoadDimension struct {
	// Name 是维度标识，Adapter 内部用它把取值翻译成具体压测参数。
	Name string `json:"name"`
	// Label 是可读名称（前端展示用）。
	Label string `json:"label,omitempty"`
	// Unit 是单位（如 "个" / "MB" / "次/秒"），纯展示，平台不参与计算。
	Unit string `json:"unit,omitempty"`
	// Values 是候选取值（统一为字符串，由 Adapter 负责解析成数值或枚举）。
	Values []string `json:"values"`
	// Default 是默认取值，必须落在 Values 内；留空表示「由 Adapter 自决」。
	Default string `json:"default,omitempty"`
	// Required 标记该维度必须由用户显式指定取值。
	Required bool `json:"required,omitempty"`
	// Full 标记该维度参与穷举（笛卡尔积）；false 表示只在组合时取 Default 作为固定参数。
	Full bool `json:"full,omitempty"`
	// Description 是维度说明（前端展示用）。
	Description string `json:"description,omitempty"`
}

// EffectiveValues 返回去空白、去重（保持声明顺序）后的候选取值。
//
// 平台侧所有组合计算都基于该方法，保证「空白取值」「重复取值」不会污染用例集合。
func (d LoadDimension) EffectiveValues() []string {
	if len(d.Values) == 0 {
		return nil
	}
	out := make([]string, 0, len(d.Values))
	seen := make(map[string]bool, len(d.Values))
	for _, v := range d.Values {
		val := strings.TrimSpace(v)
		if val == "" || seen[val] {
			continue
		}
		seen[val] = true
		out = append(out, val)
	}
	return out
}

// EffectiveDefault 返回去空白后的默认取值（空字符串表示未声明默认值）。
func (d LoadDimension) EffectiveDefault() string {
	return strings.TrimSpace(d.Default)
}

// ValidateDimension 校验单个维度定义是否自洽：
// Name 非空白、Values 至少有一个非空白取值、Default（若声明）必须落在 Values 内。
func ValidateDimension(d LoadDimension) error {
	name := strings.TrimSpace(d.Name)
	if name == "" {
		return fmt.Errorf("负载维度 name 不能为空")
	}
	values := d.EffectiveValues()
	if len(values) == 0 {
		return fmt.Errorf("负载维度 %q 的 values 不能为空（至少声明一个候选取值）", name)
	}
	def := d.EffectiveDefault()
	if def == "" {
		return nil
	}
	for _, v := range values {
		if v == def {
			return nil
		}
	}
	return fmt.Errorf("负载维度 %q 的 default=%q 不在 values 内", name, def)
}

// ValidateDimensions 校验一组维度定义：逐个自洽 + name 不重复。
//
// 允许传入空切片（等价于「该 Adapter 不声明任何负载维度」）。
func ValidateDimensions(dims []LoadDimension) error {
	if len(dims) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(dims))
	for i := range dims {
		if err := ValidateDimension(dims[i]); err != nil {
			return fmt.Errorf("第 %d 个负载维度不合法: %w", i+1, err)
		}
		name := strings.TrimSpace(dims[i].Name)
		if seen[name] {
			return fmt.Errorf("负载维度 name 重复: %s", name)
		}
		seen[name] = true
	}
	return nil
}

// FindLoadDimension 按 name（去空白后精确匹配）查找维度定义。
func FindLoadDimension(dims []LoadDimension, name string) (LoadDimension, bool) {
	target := strings.TrimSpace(name)
	for i := range dims {
		if strings.TrimSpace(dims[i].Name) == target {
			return dims[i], true
		}
	}
	return LoadDimension{}, false
}

// SplitLoadDimensions 把维度拆成「参与穷举」与「固定取默认值」两组（保持声明顺序）。
//
// 若没有任何维度标记 Full，则全部维度都参与穷举（否则组合只剩一个用例，失去意义）。
func SplitLoadDimensions(dims []LoadDimension) (enumerated []LoadDimension, fixed []LoadDimension) {
	anyFull := false
	for i := range dims {
		if dims[i].Full {
			anyFull = true
			break
		}
	}
	for i := range dims {
		if !anyFull || dims[i].Full {
			enumerated = append(enumerated, dims[i])
			continue
		}
		fixed = append(fixed, dims[i])
	}
	return enumerated, fixed
}
