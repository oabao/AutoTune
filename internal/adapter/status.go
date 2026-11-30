package adapter

// AdapterStatus 描述 Adapter 的运行状态（P1 插件状态机）。
//
// 语义分层：
//   - 底层访问（Get/GetManifest/List）不感知状态，始终返回全部条目；
//   - 解析层（ListBy*/ResolveLanguage/ResolveDomainByID）仅命中 enabled；
//   - error 为预留状态（未来由「注册/兼容性校验失败」写入），P1 解析层将其与 disabled 同等对待。
type AdapterStatus string

const (
	// StatusEnabled 表示 Adapter 可参与解析与执行。
	StatusEnabled AdapterStatus = "enabled"
	// StatusDisabled 表示 Adapter 被停用，不再被解析命中。
	StatusDisabled AdapterStatus = "disabled"
	// StatusError 表示 Adapter 处于错误状态（预留），解析层同样不命中。
	StatusError AdapterStatus = "error"
)

// IsValidStatus 判断状态字符串是否合法（enabled / disabled / error）。
func IsValidStatus(s string) bool {
	switch AdapterStatus(s) {
	case StatusEnabled, StatusDisabled, StatusError:
		return true
	default:
		return false
	}
}
