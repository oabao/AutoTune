// Package controlplane 实现 Control Plane 的 Web API 层（对齐 ControlPlane §13 与 §6 工作台）。
//
// 它把 RSI Core（optimizer/adapter/benchmark）的能力包装成前端可消费的干净 DTO，
// 并负责任务状态机、Agent 事件流与 SSE 推送。LLM + Agent 自回归在后续接入后复用同一事件通道。
package controlplane

import (
	"strings"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/model"
	"rsi-platform/internal/optimizer"
)

// Constraint 是硬约束（D02 §3.2）。
type Constraint struct {
	Metric   string  `json:"metric"`
	Operator string  `json:"operator"`
	Value    float64 `json:"value"`
}

// Goal 是结构化的优化目标。
type Goal struct {
	Object         *model.ObjectRef `json:"object,omitempty"`
	GoalID         string           `json:"goal_id,omitempty"`
	Minimize       []string         `json:"minimize"`
	Constraints    []Constraint     `json:"constraints"`
	MaxExperiments int              `json:"max_experiments"`
}

// Program 是前端展示的程序元数据。
//
// 前 6 个字段是历史契约（前端列表/任务页已依赖），不得改名或删除；
// 其余为「程序注册」能力新增的字段（omitempty，内置 demo 不配置时为缺省）。
type Program struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Language string   `json:"language"`
	Minimize []string `json:"minimize"`
	Status   string   `json:"status"`
	Adapter  string   `json:"adapter"`

	// AdapterID 是解析该程序使用的 Adapter ID（内置 demo 为空，展示用 Adapter 字段）。
	AdapterID string `json:"adapter_id,omitempty"`
	// Workers / WarmupSeconds 是程序声明的并行度与预热时长。
	Workers       int `json:"workers,omitempty"`
	WarmupSeconds int `json:"warmup_seconds,omitempty"`
	// ProgramType / SourceType 是资源链与组合所需的分类（service/cli/distributed、binary/docker/source）。
	ProgramType string `json:"program_type,omitempty"`
	SourceType  string `json:"source_type,omitempty"`
	// DomainAdapter 是可选的领域适配器 ID。
	DomainAdapter string `json:"domain_adapter,omitempty"`
	// ContextConfig 是程序上下文默认配置（已解析 $demoBin / $workDir 模板）。
	ContextConfig map[string]interface{} `json:"context_config,omitempty"`
	// Environments 是编译/运行/压测客户端三类环境（nil = 全部本机执行）。
	Environments *adapter.ProgramEnvironments `json:"environments,omitempty"`
	// BuildSpec 是构建/测试/验证契约（用户声明）。
	BuildSpec *adapter.BuildSpec `json:"build_spec,omitempty"`

	EvolutionContract adapter.EvolutionContract `json:"evolution_contract"`
	rowVersion        int64
	// LoadMatrix 是负载矩阵配置（nil = 未配置，走单场景 Benchmark 历史路径）。
	LoadMatrix *benchmark.LoadMatrix `json:"load_matrix,omitempty"`
	// LoadDimensions 是 Adapter Manifest 声明的负载维度（null/省略 = 该 Adapter 不支持矩阵）。
	LoadDimensions []adapter.LoadDimension `json:"load_dimensions,omitempty"`
	// Builtin 标记内置程序（内置程序不可删除）。
	Builtin bool `json:"builtin"`
	// CreatedAt / UpdatedAt 是注册/更新时间（RFC3339）。
	CreatedAt string `json:"created_at,omitempty"`
	UpdatedAt string `json:"updated_at,omitempty"`
}

// Parameter 是统一参数模型（D07 §3.1）。
type Parameter struct {
	Name    string      `json:"name"`
	Type    string      `json:"type"`
	Min     float64     `json:"min,omitempty"`
	Max     float64     `json:"max,omitempty"`
	Step    float64     `json:"step,omitempty"`
	Enum    []string    `json:"enum,omitempty"`
	Default interface{} `json:"default,omitempty"`
}

// FunctionInfo 是统一程序模型中的函数摘要（D03 §3.3.1）。
type FunctionInfo struct {
	Name          string   `json:"name"`
	QualifiedName string   `json:"qualified_name,omitempty"` // 新增：如 math::sum / A::sum / Main.sum
	Owner         string   `json:"owner,omitempty"`          // 新增：直接归属作用域，如 A / math / Main
	LineStart     int      `json:"line_start,omitempty"`
	LineEnd       int      `json:"line_end,omitempty"`
	Calls         []string `json:"calls,omitempty"`
}

// DomainCapability 是领域能力摘要（D03 §3.5 Component Adapter）。
type DomainCapability struct {
	Name        string `json:"name"`        // 操作名，如 collect_compaction_metrics
	Label       string `json:"label"`       // 中文标签
	Description string `json:"description"` // 描述
	Available   bool   `json:"available"`   // 当前 Adapter 是否实现该领域能力
}

// DiscoveryReport 是程序自动发现报告（ControlPlane §4.4）。
type DiscoveryReport struct {
	ProgramID          string             `json:"program_id"`
	Language           string             `json:"language"`
	Module             string             `json:"module"`
	ParseEngine        string             `json:"parse_engine,omitempty"` // 新增：ast | regex
	GoVersion          string             `json:"go_version,omitempty"`
	Parameters         []Parameter        `json:"parameters"`
	Capabilities       []string           `json:"capabilities"`
	Limitations        []string           `json:"limitations"`
	Functions          []FunctionInfo     `json:"functions,omitempty"`
	Dependencies       []string           `json:"dependencies,omitempty"`
	LanguageAdapter    string             `json:"language_adapter,omitempty"`
	DomainAdapter      string             `json:"domain_adapter,omitempty"`
	DomainCapabilities []DomainCapability `json:"domain_capabilities,omitempty"`
}

// Candidate 是优化候选（D02 §8.3 + 评价）。
type Candidate struct {
	CandidateID string `json:"candidate_id"`
	ParentID    string `json:"parent_id"`
	// Config 是候选的参数取值表。
	//
	// ★ **数值类型在两条路径不同（T05 实测）**：
	//
	//	live 路径   int / int64（来自引擎内存）
	//	历史路径    float64（JSONB 往返后，JSON 只有一种数字类型）
	//
	// 两者序列化成 JSON **完全相同**，所以前端/CLI 看不出差别 —— 测试里也不该
	// 用 reflect.DeepEqual 比（那会逼出一种「为了绿把 int 转 float64」的假一致，
	// 一致性测试用的是 JSON 比较）。
	//
	// 但**消费侧有真实风险**：`cfg["workers"].(int)` 这类裸断言会在 live 路径成立、
	// 在历史路径 panic。而 T05 存在的全部意义就是消除两条路径的行为差 ——
	// 留一个「只在历史路径 panic」的类型差，等于把同一类缺陷换了个位置。
	//
	// 禁令：**读数值必须走统一归一化（json.Number 或显式 float64 转换），
	// 不许裸断言**。当前全库对 Config 的断言只有字符串（往返不变），所以今天安全；
	// 这条是给将来那个想写 `. (int)` 的人看的。
	Config         map[string]interface{} `json:"config"`
	Classification string                 `json:"classification"`
	Metrics        map[string]float64     `json:"metrics"`
	Correctness    bool                   `json:"correctness"`
	// Reason 是分类的可读原因，来自评价落库的 correctness_result.reason。
	// 前端据此把「候选无效」展开成「为什么无效」，不必再去后台翻日志。
	//
	// 非 VALID 时是失败原因；VALID 时若非空，则是统计判定的补充说明
	// （仓库侧 correctness_result.reason_kind=statistical_note，见 DEC-013）。
	Reason string `json:"reason,omitempty"`

	// Qualifications 是这份候选数据**不具备/受限评价资格**的记录（P1-3 T02）。
	//
	// 为什么必须有：`optimizer.EvaluatedCandidate.Qualifications` 早就存在，
	// 但它只出现在原始 optimizer.Report 里，控制面逐字段拷贝时漏了这一项 ——
	// 于是 API/前端看不到任何一个资格限定（P0-2 只修了「产生与消费」，
	// 没修「可见性」）。用户会看到「候选被排除在前沿外」却没有任何理由。
	//
	// 与 Classification 正交：分类回答「候选本身好不好」，这里回答
	// 「这份数据能不能用来下结论」。分类不改，资格照样记录。
	Qualifications []CandidateQualification `json:"qualifications,omitempty"`

	// QualificationsStatus 是**契约层的唯一真源**：这份响应的资格数据是"记录过"
	// 还是"没记录"。
	//
	//	recorded       —— 资格来自引擎（实时路径）或来自落库的资格列（历史路径）
	//	not_persisted  —— 该评价写于 T05 之前，资格**未记录**（已知限制）
	//
	// ★ **任何消费方都不许用 `len(Qualifications)==0` 判断"没有资格"**，必须读本字段。
	//
	// 理由：多数客户端语言把 JSON `null` 与 `[]` 都读成"空数组"，而这两种情况的
	// 结论相反 —— `not_persisted` 是「不知道」，`recorded` + 空数组是「核对过、
	// 无问题」。同时依赖「nil vs []」和「status 位」两套表示，它们一定会漂移
	// （status 说 not_persisted 而数组非空时，谁是对的？）。
	// DB 层列可空只是存储细节，契约层的真源只有这一个字段。
	//
	// 同一条教训的第二次出现：第一次是「`Healthy=false` 需要 `NotProbed` 来补
	// 『没探』」——被折叠掉的区分等于没有区分。
	QualificationsStatus string `json:"qualifications_status"`
}

// 资格记录状态（见 Candidate.QualificationsStatus）。
const (
	// QualificationsRecorded 表示资格数据是**记录过的**（可能为空 = 确实无问题）。
	QualificationsRecorded = "recorded"
	// QualificationsNotPersisted 表示该评价没有记录资格（T05 之前的旧数据）。
	// 消费方必须把它显示为「不知道 / 未记录」，**不得**显示为「无资格问题」。
	QualificationsNotPersisted = "not_persisted"
)

// qualificationsToRecords 把引擎侧资格转成落库形态（空也返回非 nil 空切片）。
//
// 为什么空也要非 nil：JSONB 里 `[]` 与 NULL 在语义上相反，见 Candidate.QualificationsStatus。
func qualificationsToRecords(qs []optimizer.Qualification) []model.QualificationRecord {
	out := make([]model.QualificationRecord, 0, len(qs))
	for _, q := range qs {
		if q.Code == "" {
			continue
		}
		out = append(out, model.QualificationRecord{Code: q.Code, Reason: q.Reason})
	}
	return out
}

// qualificationsFromRecords 把落库形态转回 DTO。
func qualificationsFromRecords(rs []model.QualificationRecord) []CandidateQualification {
	if len(rs) == 0 {
		return nil
	}
	out := make([]CandidateQualification, 0, len(rs))
	for _, r := range rs {
		out = append(out, CandidateQualification{
			Code:          r.Code,
			Reason:        r.Reason,
			Disqualifying: optimizer.IsDisqualifying(r.Code),
		})
	}
	return out
}

// CandidateQualification 是资格限定的对外形状。
//
// 为什么不直接暴露 optimizer.Qualification：DTO 是对外契约（API/前端），
// 让它指向内部类型意味着 optimizer 里加一个字段就静默改了 API 形状。
type CandidateQualification struct {
	// Code 是稳定机器码（如 DEPENDENCY_PARTIALLY_UNPROBED）。
	Code string `json:"code"`
	// Reason 是给人看的中文说明。
	Reason string `json:"reason,omitempty"`
	// Disqualifying 说明这条限定是否**剥夺**评价资格。
	//
	// 必须由服务端算好：前端若自己维护码表，新增码时会漂移成
	// 「提示」与「排除」不分 —— 而这两者的用户可见后果完全不同
	// （一个仍进 Pareto，一个不进）。
	Disqualifying bool `json:"disqualifying"`
}

// MetricStats 是单指标统计量。
type MetricStats struct {
	Mean   float64 `json:"mean"`
	Median float64 `json:"median"`
	StdDev float64 `json:"stddev"`
}

// Experiment 是候选的一次实验执行。
type Experiment struct {
	ExperimentID string                 `json:"experiment_id"`
	CandidateID  string                 `json:"candidate_id"`
	Status       string                 `json:"status"`
	Rounds       int                    `json:"rounds"`
	Metrics      map[string]MetricStats `json:"metrics"`
	Correctness  bool                   `json:"correctness"`
}

// Report 是优化报告。
type Report struct {
	Goal                Goal               `json:"goal"`
	Baseline            map[string]float64 `json:"baseline"`
	Candidates          []Candidate        `json:"candidates"`
	ParetoFront         []Candidate        `json:"pareto_front"`
	Improvement         map[string]float64 `json:"improvement"`
	ClassificationCount map[string]int     `json:"classification_count"`

	// PracticalEffects 是本次判定**实际生效**的指标门槛表（指标名 → 比例，含平台缺省）。
	//
	// 与 Goal 里的字段不是一回事：Goal 是**用户提交**的目标（用户端未开放阈值声明，
	// 所以那里永远没有这个键），这里是平台**实际用的**门槛（Adapter 声明 + 回落缺省）。
	// 放在报告层而不是 Goal 层，是因为它必须能被前端展示与事后复核 ——
	// 「这批候选按什么门槛判的」是结论的一部分，不该只存在于服务端日志里。
	PracticalEffects map[string]float64 `json:"practical_effects,omitempty"`

	// Skips / SkipCounts / SkipsTotal 是「测量前跳过」的明细、按码计数与总数（N45）。
	//
	// 三者由服务端的唯一入口一次算出（明细 → 计数 → 总数），任何一处不相等就是 bug。
	// 三级粒度的理由：
	//
	//	Skips      —— 排障：哪一组参数没测、为什么（含原始错误）
	//	SkipCounts —— 一眼读出「3 个没测，其中 2 个要平台对账、1 个可重试」
	//	SkipsTotal —— 只关心「测了几个」的下游不必枚举码
	//
	// ★ SkipCounts 的零值与**收口事件**的不对称是刻意的（别去「统一」）：
	//
	//	skip_counts（本字段）  只列**出现过**的码。计数为 0 的码不出现，绝不铺
	//	                      `"": 0` 的底 —— 本字段可复算（明细就在同一份响应里），
	//	                      `Σ skip_counts == skips_total` 是硬不变量，而零值底
	//	                      会让「哪些码真的出现过」这个集合不可信。
	//	收口事件（事件流）     必须**无条件**写「未归因 N 个」，N=0 也要写 ——
	//	                      事件是一次的，漏了就再也看不到，「这一轮确实没有未归因」
	//	                      与「这一版忘了统计」必须可区分。
	//
	// 一句话：**事件回答「有没有断」，报告回答「断在哪」。**
	// 看到两处不一致就动手统一的人会弄坏上面那条不变量 —— 所以这段写在这儿。
	Skips      []SkipRecord   `json:"skips,omitempty"`
	SkipCounts map[string]int `json:"skip_counts,omitempty"`
	SkipsTotal int            `json:"skips_total,omitempty"`

	// SkipsStatus 是**契约层的唯一真源**：这份响应的跳过数据是"记录过"还是"没记录"。
	//
	//	recorded       —— 跳过记录来自引擎（实时路径）或来自落库的跳过列（历史路径）
	//	not_persisted  —— 该任务写于 N45 之前，跳过**未记录**（已知限制）
	//
	// ★ **任何消费方都不许用 `len(Skips)==0` 判断"没有跳过"**，必须读本字段。
	//
	// 理由与 Candidate.QualificationsStatus 完全相同（同一条教训的第三次出现）：
	// 多数客户端语言把 JSON `null` 与 `[]` 都读成空数组，而这两种情况的结论相反 ——
	// `not_persisted` 是「不知道」，`recorded` + 空数组是「核对过、一个都没跳过」。
	//
	// ★ 落地提醒：`skips` 带 omitempty，**空的时候字段会缺席**。这不是可以靠
	// 「看字段在不在」替代本字段的理由 —— 那等于要求每个客户端自己实现一套
	// 「缺席 = 不知道」的约定，而 omission 与「服务端版本旧」无法区分。
	SkipsStatus string `json:"skips_status"`
}

// 跳过记录状态（见 Report.SkipsStatus）。
const (
	// SkipsRecorded 表示跳过数据是**记录过的**（可能为空 = 确实没跳过）。
	SkipsRecorded = "recorded"
	// SkipsNotPersisted 表示该任务没有记录跳过（N45 之前的旧数据）。
	// 消费方必须把它显示为「不知道 / 未记录」，**不得**显示为「没有跳过」。
	SkipsNotPersisted = "not_persisted"
)

// SkipRecord 是一条「候选没有被测到」的对外形状。
//
// 为什么不直接暴露 optimizer.SkipRecord：DTO 是对外契约（API/前端），让内部类型
// 出现在契约里意味着 optimizer 里加一个字段就静默改了 API 形状。
type SkipRecord struct {
	// CandidateID 供与事件流对账（源码候选可能为空）。
	CandidateID string `json:"candidate_id,omitempty"`
	// Config 是没被测到的那一组参数。
	Config map[string]interface{} `json:"config,omitempty"`
	// Stage 是位置轴：APPLY（配置未生效）/ PRECHECK（配置已生效、测量未开始）/
	// MEASURE（测量已开始、未产出可比数据）。
	Stage string `json:"stage"`
	// Cause 是原因码（空串 = 未归因）。
	Cause string `json:"cause"`
	// Reason 是原样保留的自由文本（含 `%v` 的具体错误：排障第一手信息）。
	Reason string `json:"reason"`

	// 以下三个布尔由**服务端派生**（原因码的判据），不落库。
	//
	// 必须由服务端算好：前端若自己维护码表，新增码时会漂移成「可重试」与
	// 「需对账」不分 —— 而这两者的用户可见后果完全不同（一个该重跑，一个该改代码）。
	//
	// Retriable 报告「重跑一次有没有可能变好」。
	Retriable bool `json:"retriable"`
	// BlamesCandidate 报告「这件事算不算候选的错」。
	//
	// 归因方向是**保守**的：判成环境最多多试一次，判成候选会让好候选被永久淘汰。
	BlamesCandidate bool `json:"blames_candidate"`
	// NeedsDeclarationAudit 报告「是否需要对账声明与实际能力」。
	NeedsDeclarationAudit bool `json:"needs_declaration_audit"`
}

// skipRecordsFromOptimizer 把引擎侧跳过记录转成 DTO（含三个派生布尔）。
func skipRecordsFromOptimizer(recs []optimizer.SkipRecord) []SkipRecord {
	if len(recs) == 0 {
		return nil
	}
	out := make([]SkipRecord, 0, len(recs))
	for _, r := range recs {
		out = append(out, skipRecordDTO(r.CandidateID, r.Config, string(r.Stage), string(r.Cause), r.Reason))
	}
	return out
}

// skipRecordsFromModel 把落库形态转成 DTO（历史路径）。
//
// 派生布尔由原因码**重新计算**：落库不存它们（同一事实存两份必然漂移 ——
// 判据改一次，历史行里仍是旧结论，读的人无从知道该信哪个）。
func skipRecordsFromModel(recs []model.SkipRecordRecord) []SkipRecord {
	if len(recs) == 0 {
		return nil
	}
	out := make([]SkipRecord, 0, len(recs))
	for _, r := range recs {
		out = append(out, skipRecordDTO(r.CandidateID, r.Config, r.Stage, r.Cause, r.Reason))
	}
	return out
}

// skipRecordDTO 组装一条 DTO（派生布尔只在这里算，两条路径共用同一份实现）。
func skipRecordDTO(candidateID string, config map[string]interface{}, stage, cause, reason string) SkipRecord {
	c := adapter.SkipCause(cause)
	return SkipRecord{
		CandidateID:           candidateID,
		Config:                config,
		Stage:                 stage,
		Cause:                 cause,
		Reason:                reason,
		Retriable:             c.Retriable(),
		BlamesCandidate:       c.BlamesCandidate(),
		NeedsDeclarationAudit: c.NeedsDeclarationAudit(),
	}
}

// skipRecordsToModel 把引擎侧跳过记录转成落库形态（空也返回非 nil 空切片）。
//
// 为什么空也要非 nil：JSONB 里 `[]` 与 NULL 结论相反，见 Report.SkipsStatus。
func skipRecordsToModel(recs []optimizer.SkipRecord) []model.SkipRecordRecord {
	out := make([]model.SkipRecordRecord, 0, len(recs))
	for _, r := range recs {
		out = append(out, model.SkipRecordRecord{
			CandidateID: r.CandidateID,
			Config:      r.Config,
			Stage:       string(r.Stage),
			Cause:       string(r.Cause),
			Reason:      r.Reason,
		})
	}
	return out
}

// attachSkipFields 把跳过三字段 + 状态写进 DTO（唯一写入点，保证三者自洽）。
//
// counts 与 total 由明细**重新统计**，不信任任何传入的旧值：明细/计数/总数不相等
// 就是 bug，而最省事的做法（各自赋值）恰恰会制造这种 bug。
//
// status 必须由调用方显式给（recorded / not_persisted）：**不许**用 `skips == nil`
// 推断状态。那条推断在两个方向上都会错：引擎记录过「0 个跳过」时 skips 也可以是空的
// （结论是"核对过、没跳过"），而未记录的旧任务恰好也是空的（结论是"不知道"）。
func attachSkipFields(r *Report, skips []SkipRecord, status string) {
	r.SkipsStatus = status
	if status == SkipsNotPersisted {
		// 未记录：明细/计数/总数全部留零，唯一的结论来源是 SkipsStatus。
		return
	}
	if skips == nil {
		// recorded + 空明细：非 nil 空切片，让「记录过、一个都没跳过」在 Go 侧
		// 也读得出来（不依赖 JSON 的 null/[] 差别）。
		skips = make([]SkipRecord, 0)
	}
	r.Skips = skips
	r.SkipsTotal = len(skips)
	counts := make(map[string]int, 4)
	for _, s := range skips {
		counts[s.Cause]++
	}
	if len(counts) == 0 {
		return
	}
	r.SkipCounts = counts
}

// AgentEvent 是推送到前端的实时事件。
//
// Round 是事件所属的自回归轮次：0 表示「不属于任何轮次」（DISCOVERING / BASELINING /
// ANALYZING / 源码优化等阶段），1..N 表示第 N 轮迭代产生的事件，供前端按轮次分组、
// 画出「每轮指标演进」的时间轴。
type AgentEvent struct {
	Seq     int    `json:"seq"`
	Round   int    `json:"round,omitempty"`
	Role    string `json:"role"`
	Type    string `json:"type"`
	Stage   string `json:"stage,omitempty"`
	Message string `json:"message"`
	At      string `json:"at"`

	Visibility *model.CandidateVisibility `json:"candidate_visibility,omitempty"`
}

// Task 是优化任务的完整状态。
type Task struct {
	verificationHash string
	Object           *model.ObjectRef   `json:"object,omitempty"`
	TaskID           string             `json:"task_id"`
	ProgramID        string             `json:"program_id"`
	ProgramName      string             `json:"program_name"`
	Status           string             `json:"status"`
	Goal             Goal               `json:"goal"`
	Baseline         map[string]float64 `json:"baseline,omitempty"`
	StartedAt        string             `json:"started_at"`
	FinishedAt       string             `json:"finished_at,omitempty"`
	Error            string             `json:"error,omitempty"`
	Hypothesis       string             `json:"hypothesis,omitempty"`

	// SearchStrategy / Rounds 是任务的运行参数（grid / random / auto；优化迭代轮数）。
	// 对外可见 + 落库，原因：重跑（Rerun）与续跑（ResumeTask）都要按原样复用它们，
	// 用户也需要能核对「这次任务到底是按什么策略跑的」。
	SearchStrategy string `json:"search_strategy,omitempty"`
	Rounds         int    `json:"rounds,omitempty"`
	// GenerationLimits 是本任务的产出量配置（每轮候选数 / 假设数区间），语义同
	// CreateTaskRequest.GenerationLimits。回填自 DB，供页面展示与重跑复用。
	GenerationLimits *optimizer.GenerationLimits `json:"generation_limits,omitempty"`
	Report           *Report                     `json:"report,omitempty"`
	Candidates       []Candidate                 `json:"candidates,omitempty"`
	Experiments      []Experiment                `json:"experiments,omitempty"`
	Events           []AgentEvent                `json:"events,omitempty"`

	// ResumedFromRound / EvalsRestored 仅在「从检查点续跑」的任务上有值：
	// 该任务从第 ResumedFromRound 轮之后继续，恢复了 EvalsRestored 个候选结果。
	ResumedFromRound int `json:"resumed_from_round,omitempty"`
	EvalsRestored    int `json:"evals_restored,omitempty"`
}

// CreateTaskRequest 是创建任务的请求体。
type CreateTaskRequest struct {
	Objects        model.ObjectRefs `json:"objects"`
	frozenContract adapter.FrozenContract
	ProgramID      string `json:"program_id"`
	Goal           Goal   `json:"goal"`
	SearchStrategy string `json:"search_strategy"` // grid / random / auto（空 = auto）
	Rounds         int    `json:"rounds"`
	// GenerationLimits 是本任务的产出量配置（每轮至少/至多几个候选、至少/至多几条假设）。
	//
	// 用值类型而不是指针：零值天然表示「没配置 → 用默认值」（见
	// optimizer.NormalizeGenerationLimits），调用方不需要区分「没传」和「传了全 0」。
	// 归一化与校验在 Runner.Create 里做一次，执行侧只看到合法值。
	GenerationLimits optimizer.GenerationLimits `json:"generation_limits"`
}

// goalFromOptimizer 将 optimizer.Goal 转换为 DTO。
func goalFromOptimizer(g *optimizer.Goal) Goal {
	goal := Goal{
		Object:         g.Object,
		GoalID:         g.ID,
		Minimize:       g.Minimize,
		MaxExperiments: g.MaxExperiments,
		Constraints:    make([]Constraint, 0, len(g.Constraints)),
	}
	for _, c := range g.Constraints {
		goal.Constraints = append(goal.Constraints, Constraint{Metric: c.Metric, Operator: c.Operator, Value: c.Value})
	}
	return goal
}

// goalToOptimizer 将 DTO 转换为 optimizer.Goal。
func goalToOptimizer(g Goal) *optimizer.Goal {
	goal := &optimizer.Goal{
		Object:         g.Object,
		ID:             g.GoalID,
		Minimize:       g.Minimize,
		MaxExperiments: g.MaxExperiments,
		Constraints:    make([]optimizer.Constraint, 0, len(g.Constraints)),
	}
	for _, c := range g.Constraints {
		goal.Constraints = append(goal.Constraints, optimizer.Constraint{Metric: c.Metric, Operator: c.Operator, Value: c.Value})
	}
	return goal
}

// candidateFromOptimizer 将 optimizer.EvaluatedCandidate 转换为 DTO。
func candidateFromOptimizer(ec *optimizer.EvaluatedCandidate) Candidate {
	c := Candidate{
		CandidateID:    ec.Candidate.ID,
		ParentID:       ec.Candidate.ParentID,
		Config:         ec.Candidate.Config,
		Classification: ec.Evaluation.Classification,
		Metrics:        ec.Evaluation.Metrics,
		Correctness:    ec.Evaluation.Correctness,
		// Reason 必须与历史路径**逐字一致**（T05）。
		//
		// 历史路径读的是 SaveOutcome 写进 CorrectnessResult["reason"] 的值，而那边
		// 写之前做了 strings.TrimSpace。这里若直接拷原值，一条带前后空格的 reason
		// 就会让两条路径不等。
		//
		// 注意这里刻意**不写**「这是唯一的坑」：写这句话时我以为只有 TrimSpace，
		// 后来实测又发现 Config 的数值类型在两条路径不同（见 Config 字段注释）。
		// 「写的时候是对的」不构成辩护 —— 排他性措辞（唯一/只/仅）一经写出，
		// 实现一扩展就会变成主动误导，而读者会先信注释、不去查实现。
		Reason: strings.TrimSpace(ec.Evaluation.Reason),
		// 实时响应的资格来自引擎，一定是"记录过"的。
		QualificationsStatus: QualificationsRecorded,
	}
	if c.Config == nil {
		c.Config = map[string]interface{}{}
	}
	// 资格逐条拷贝（含「是否剥夺」的服务端判定）。
	//
	// 这里漏拷贝过一次（P0-2 的残留缺口）：用户能看到候选被挡在前沿外，
	// 却看不到理由。逐字段拷贝的转换函数每加一个字段都要问一遍
	// 「不拷会不会让人看不懂报告」。
	if len(ec.Qualifications) > 0 {
		c.Qualifications = make([]CandidateQualification, 0, len(ec.Qualifications))
		for _, q := range ec.Qualifications {
			c.Qualifications = append(c.Qualifications, CandidateQualification{
				Code:          q.Code,
				Reason:        q.Reason,
				Disqualifying: optimizer.IsDisqualifying(q.Code),
			})
		}
	}
	return c
}

// reportFromOptimizer 将 optimizer.Report 转换为 DTO。
func reportFromOptimizer(r *optimizer.Report) *Report {
	if r == nil {
		return nil
	}
	out := &Report{
		Goal:                goalFromOptimizer(r.Goal),
		Baseline:            r.Baseline,
		Improvement:         r.Improvement,
		ClassificationCount: r.ClassificationCount,
		Candidates:          make([]Candidate, 0, len(r.Candidates)),
		ParetoFront:         make([]Candidate, 0, len(r.ParetoFront)),
		PracticalEffects:    r.PracticalEffects,
	}
	for _, ec := range r.Candidates {
		out.Candidates = append(out.Candidates, candidateFromOptimizer(ec))
	}
	for _, ec := range r.ParetoFront {
		out.ParetoFront = append(out.ParetoFront, candidateFromOptimizer(ec))
	}
	// 跳过记录（N45）：实时路径的数据一定来自引擎，所以状态恒为 recorded。
	//
	// 注意 report.Skips == nil 时仍标 recorded：引擎侧的 nil 只可能出现在
	// 「自己拼了一份 Report」的非引擎路径上（测试/工装），而实时 API 返回的
	// Report 一律由 AttachSkips 写过。这里标 recorded + 空明细 = 「核对过、没跳过」，
	// 这个结论在实时路径上是安全的：跳过事件与报告同一次运行产出。
	attachSkipFields(out, skipRecordsFromOptimizer(r.Skips), SkipsRecorded)
	return out
}
