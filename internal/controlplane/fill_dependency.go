package controlplane

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
)

// 本文件实现 ①-A 节点 4：填写并校验外部依赖信息。
//
// 设计依据：docs/design/evolution-core-flow-design.md §2 节点 4
//   「填写并校验外部依赖信息 —— 不足 → NEEDS_USER_INPUT」
//
// 职责边界（与节点 9/19 不重叠）：
//
//	节点 4（本文件）：依赖**契约**完整性 + 可达性预校验
//	节点 9：发现实际依赖调用、拓扑和数据流（可为空）
//	节点 19：容量和稳定工作点验证（无依赖才 SKIPPED）
//
// 若节点 4 也去做拓扑发现和容量摸底，会与 9/19 重复，
// 且把「填表校验」这种秒级操作拖成分钟级。
// 它真正该做的是**尽早**拦下「依赖信息都没填全」——
// 拖到节点 19 才发现，前面 15 个节点的工作全白做。

// CheckModeTCP 表示用 TCP 连通性做可达性校验。
const CheckModeTCP = "tcp"

// CodeDependencyIncomplete 表示依赖信息不完整。
const CodeDependencyIncomplete = "DEPENDENCY_INCOMPLETE"

// CodeDependencyUnreachable 表示必需依赖不可达。
const CodeDependencyUnreachable = "DEPENDENCY_UNREACHABLE"

// CodePlaintextSecret 表示检测到明文凭证。
const CodePlaintextSecret = "PLAINTEXT_SECRET_DETECTED"

// CodeBindingMissing 表示未绑定 Worker 就填依赖。
const CodeBindingMissing = "BINDING_MISSING"

// FillDependencyInput 是「填写并校验外部依赖信息」节点的输入。
type FillDependencyInput struct {
	Dependencies []DependencySpec `json:"dependencies"`

	// AllowNone 显式声明「本程序没有外部依赖」。
	//
	// 与「没填」严格区分：
	// 前者是事实（设计文档 §2 节点 9/19 允许），后者是缺陷。
	// 不区分的话，漏填的程序会一路跑到节点 19 才发现问题。
	AllowNone bool `json:"allow_none"`

	// DialTimeoutMs 是可达性探测超时（毫秒）。
	//
	// 默认 2000ms。接入阶段不该为依赖探测等太久 ——
	// 这里探不通通常也意味着后面实验会失败，早失败比晚失败好。
	DialTimeoutMs int `json:"dial_timeout_ms"`
}

// FillDependencyOutput 是节点 4 的产出。
type FillDependencyOutput struct {
	Manifest DependencyManifest `json:"manifest"`
}

// plaintextSecretPatterns 用于在 endpoint / metadata 里识别明文凭证。
//
// 为什么要做模式检测而不只看 CredentialRef 字段：
// 用户很容易把密码直接写进 endpoint（`postgres://user:pass@host/db`），
// 这是最常见也最危险的泄露方式，仅靠「字段名是 CredentialRef」拦不住。
var plaintextSecretPatterns = []struct {
	name string
	re   *regexp.Regexp
}{
	// scheme://user:password@host
	{"URL 内嵌密码", regexp.MustCompile(`(?i)^[a-z][a-z0-9+.-]*://[^/\s:@]+:[^/\s@]+@`)},
	// 查询串里的 token/password/secret/key
	{"查询串含凭证", regexp.MustCompile(`(?i)[?&](token|password|passwd|secret|api_?key|access_?key)=`)},
	// Bearer / Basic 认证头
	{"认证头", regexp.MustCompile(`(?i)\b(bearer|basic)\s+[A-Za-z0-9._~+/=-]{8,}`)},
}

// sensitiveMetadataKeys 是 metadata 中不允许出现的键。
var sensitiveMetadataKeys = map[string]bool{
	"password": true, "passwd": true, "pwd": true,
	"secret": true, "token": true, "api_key": true, "apikey": true,
	"access_key": true, "private_key": true, "credential": true,
}

// detectPlaintextSecret 检查一条依赖里是否含明文凭证。
//
// 返回命中的可读描述（空串表示没问题）。
func detectPlaintextSecret(d DependencySpec) string {
	// 字段层面：CredentialRef 必须是引用形式
	if d.CredentialRef != "" && !strings.HasPrefix(d.CredentialRef, "secret://") &&
		!strings.HasPrefix(d.CredentialRef, "env://") &&
		!strings.HasPrefix(d.CredentialRef, "vault://") {
		return fmt.Sprintf("依赖 %s 的 CredentialRef 必须是引用（secret:// / env:// / vault://），不能是明文", d.ID)
	}

	// endpoint 里内嵌凭证
	for _, p := range plaintextSecretPatterns {
		if p.re.MatchString(d.Endpoint) {
			return fmt.Sprintf("依赖 %s 的 endpoint 疑似含明文凭证（%s）", d.ID, p.name)
		}
	}

	// metadata 里放敏感键
	// 按键排序遍历，保证多次运行报同一个错（错误信息稳定便于排查）
	keys := make([]string, 0, len(d.Metadata))
	for k := range d.Metadata {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if sensitiveMetadataKeys[strings.ToLower(k)] {
			return fmt.Sprintf("依赖 %s 的 metadata 含敏感键 %q，请改用 CredentialRef 引用", d.ID, k)
		}
	}

	return ""
}

// validateDependencySpec 校验单条依赖的契约完整性。
//
// 返回缺失项的说明列表（空表示完整）。
func validateDependencySpec(d DependencySpec) []string {
	var missing []string

	if strings.TrimSpace(d.ID) == "" {
		missing = append(missing, "ID")
	}
	if strings.TrimSpace(d.Kind) == "" {
		missing = append(missing, "kind（依赖类型）")
	}
	if strings.TrimSpace(d.Name) == "" {
		missing = append(missing, "name（逻辑名称）")
	}

	// endpoint 对需要连接的服务/数据库/队列是必需的。
	// 但 filesystem / dataset / secret 这类不一定有 endpoint，
	// 所以只对「网络类」依赖强制要求。
	if requiresEndpoint(d.Kind) && strings.TrimSpace(d.Endpoint) == "" {
		missing = append(missing, "endpoint")
	}

	// 端口：endpoint 已含端口时不要求单独填；填了就必须合法。
	if d.Port < 0 || d.Port > 65535 {
		missing = append(missing, fmt.Sprintf("port 超出范围（%d）", d.Port))
	}

	return missing
}

// requiresEndpoint 判断某类依赖是否必须有 endpoint。
func requiresEndpoint(kind string) bool {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "service", "database", "db", "queue", "broker", "cache", "http", "grpc":
		return true
	default:
		// filesystem / dataset / secret / 其他自定义类型：endpoint 可选
		return false
	}
}

// dialTarget 拼出可达性探测目标。
//
// 端口优先取独立字段；未填则从 endpoint 里解析（如 host:5432），
// 都没有则用 kind 的常见默认端口。
func dialTarget(d DependencySpec) string {
	host := strings.TrimSpace(d.Endpoint)

	// endpoint 可能是 URL 形式（http://host:port/path），先解析出 host:port
	if strings.Contains(host, "://") {
		if u, err := url.Parse(host); err == nil && u.Host != "" {
			host = u.Host
		}
	}
	// 去掉路径部分
	if i := strings.IndexAny(host, "/?"); i >= 0 {
		host = host[:i]
	}

	if d.Port > 0 {
		// 独立端口字段优先：endpoint 可能只写了主机名
		if h, _, err := net.SplitHostPort(host); err == nil && h != "" {
			return net.JoinHostPort(h, fmt.Sprintf("%d", d.Port))
		}
		return net.JoinHostPort(host, fmt.Sprintf("%d", d.Port))
	}

	return host
}

// probeReachable 做一次 TCP 连通性探测。
func probeReachable(target string, timeout time.Duration) error {
	conn, err := net.DialTimeout("tcp", target, timeout)
	if err != nil {
		return err
	}
	_ = conn.Close()
	return nil
}

// runFillDependencyNode 是节点 4 的执行器。
func runFillDependencyNode(input *AccessNodeInput) (NodeResult, error) {
	if input == nil || input.Payload == nil {
		return NodeResult{
			Status: NodeStatusFailed,
			Code:   "DEP_INPUT_MISSING",
			Reason: "依赖节点缺少输入",
		}, fmt.Errorf("依赖节点缺少输入")
	}

	in, ok := input.Payload.(*FillDependencyInput)
	if !ok || in == nil {
		return NodeResult{
			Status: NodeStatusFailed,
			Code:   "DEP_INPUT_TYPE",
			Reason: "依赖节点输入类型错误：期望 *FillDependencyInput",
		}, fmt.Errorf("依赖节点输入类型错误：期望 *FillDependencyInput")
	}

	// 前序约束：必须先绑定 Worker。
	//
	// 依赖探测必须有执行边界。未绑定时若从控制面所在机器发起，
	// 那条网络路径与真实执行路径不同 —— 控制面探通了，
	// 不代表 Worker 也通，等于白探。
	if input.Context == nil || input.Context.Binding.WorkerID == "" {
		return NodeResult{
			Status: NodeStatusBlocked,
			Code:   CodeBindingMissing,
			Reason: "未绑定 Worker：依赖探测必须在执行边界内进行，否则探的还是控制面的网络",
		}, fmt.Errorf("未绑定 Worker，无法填依赖")
	}

	// 空依赖 + 显式声明 = 合法
	if len(in.Dependencies) == 0 {
		if !in.AllowNone {
			// 既没填依赖、也没声明无依赖：信息不足，等人明确
			return NodeResult{
				Status: NodeStatusNeedsUserInput,
				Code:   CodeNeedsUserInput,
				Reason: "未提供任何外部依赖，也未显式声明「本程序无外部依赖」。请补充依赖清单，或勾选「无外部依赖」",
			}, nil
		}
		manifest := DependencyManifest{
			Dependencies: nil,
			AllowNone:    true,
			Hash:         ComputeDependencyHash(nil, true),
		}
		return NodeResult{Status: NodeStatusDone, Output: FillDependencyOutput{Manifest: manifest}}, nil
	}

	// 契约完整性 + 明文凭证检查（先全部检查，一次性告知所有问题）
	var incomplete []string
	for _, d := range in.Dependencies {
		if msg := detectPlaintextSecret(d); msg != "" {
			return NodeResult{
				Status: NodeStatusFailed,
				Code:   CodePlaintextSecret,
				Reason: msg,
			}, fmt.Errorf("%s", msg)
		}
		if missing := validateDependencySpec(d); len(missing) > 0 {
			id := d.ID
			if id == "" {
				id = "(未命名)"
			}
			incomplete = append(incomplete, fmt.Sprintf("%s 缺少 %s", id, strings.Join(missing, "、")))
		}
	}

	if len(incomplete) > 0 {
		return NodeResult{
			Status: NodeStatusNeedsUserInput,
			Code:   CodeNeedsUserInput,
			Reason: "外部依赖信息不完整：" + strings.Join(incomplete, "；"),
		}, nil
	}

	// 可达性探测（仅对指定了 CheckMode 的依赖）
	timeout := time.Duration(in.DialTimeoutMs) * time.Millisecond
	if timeout <= 0 {
		timeout = 2 * time.Second
	}

	var degraded bool
	var unreachableRequired []string
	var unreachableOptional []string

	for _, d := range in.Dependencies {
		if !strings.EqualFold(strings.TrimSpace(d.CheckMode), CheckModeTCP) {
			// 未指定校验方式：只做契约校验，不探测
			continue
		}
		target := dialTarget(d)
		if target == "" {
			continue
		}
		if err := probeReachable(target, timeout); err != nil {
			if d.Required {
				unreachableRequired = append(unreachableRequired, fmt.Sprintf("%s(%s): %v", d.ID, target, err))
			} else {
				unreachableOptional = append(unreachableOptional, fmt.Sprintf("%s(%s)", d.ID, target))
			}
		}
	}

	// 必需依赖不可达：FAILED（可重试）
	//
	// 为什么不是 BLOCKED：端口不通可能是网络抖动或服务正在重启，
	// 重试能成。报 BLOCKED 会让运维以为必须改配置。
	if len(unreachableRequired) > 0 {
		return NodeResult{
			Status: NodeStatusFailed,
			Code:   CodeDependencyUnreachable,
			Reason: "必需依赖不可达：" + strings.Join(unreachableRequired, "；"),
		}, fmt.Errorf("必需依赖不可达：%s", strings.Join(unreachableRequired, "；"))
	}

	// 可选依赖不可达：降级但继续
	if len(unreachableOptional) > 0 {
		degraded = true
	}

	manifest := DependencyManifest{
		Dependencies: in.Dependencies,
		AllowNone:    false,
		Degraded:     degraded,
	}
	manifest.Hash = ComputeDependencyHash(manifest.Dependencies, manifest.AllowNone)

	res := NodeResult{Status: NodeStatusDone, Output: FillDependencyOutput{Manifest: manifest}}
	if degraded {
		// 降级必须在 Reason 里说清楚，否则「少了一份数据」没人知道
		res.Reason = "可选依赖不可达，已降级继续：" + strings.Join(unreachableOptional, "、")
	}
	return res, nil
}

// ComputeDependencyHash 计算依赖清单的稳定摘要。
//
// 规范化：
//   - 按 ID 排序（声明顺序与语义无关）
//   - 字符串统一 TrimSpace；kind / name / checkMode 转小写
//   - 不含 Hash 自身，避免自我循环
//
// 排序必须在归一化之后：先排后归一化的话，
// "Zlib" 和 "zlib" 会被视为两个不同 key 排在不同位置。
func ComputeDependencyHash(deps []DependencySpec, allowNone bool) string {
	type canonicalDep struct {
		ID            string   `json:"id"`
		Kind          string   `json:"kind"`
		Name          string   `json:"name"`
		Endpoint      string   `json:"endpoint"`
		Port          int      `json:"port"`
		Version       string   `json:"version"`
		CredentialRef string   `json:"credential_ref"`
		Required      bool     `json:"required"`
		CheckMode     string   `json:"check_mode"`
		// Metadata 键排序后序列化。map 直接 Marshal 在 Go 里按键排序，
		// 但显式说明依赖这个行为更安全。
		Metadata map[string]string `json:"metadata,omitempty"`
	}

	out := make([]canonicalDep, 0, len(deps))
	for _, d := range deps {
		out = append(out, canonicalDep{
			ID:            normalizeToken(d.ID),
			Kind:          normalizeToken(d.Kind),
			Name:          normalizeToken(d.Name),
			Endpoint:      normalizeToken(d.Endpoint),
			Port:          d.Port,
			Version:       normalizeToken(d.Version),
			CredentialRef: normalizeToken(d.CredentialRef),
			Required:      d.Required,
			CheckMode:     normalizeToken(d.CheckMode),
			Metadata:      d.Metadata,
		})
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].ID != out[j].ID {
			return out[i].ID < out[j].ID
		}
		return out[i].Name < out[j].Name
	})

	payload := struct {
		AllowNone bool           `json:"allow_none"`
		Deps      []canonicalDep `json:"deps"`
	}{AllowNone: allowNone, Deps: out}

	b, err := json.Marshal(payload)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:])
}
