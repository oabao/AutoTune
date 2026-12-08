# P1b 可实现规格：`internal/controlplane/` 去产品化

> 状态：**可实现规格**（架构师 高见远，2026-12-08）
> 适用分支：`feat/p1b-controlplane`（已从 `54a794d` = 最新 main 拉出）
> 效力：本文是 P1b 的**唯一施工依据**。与本文冲突的实现，以本文为准。
> 上游：`docs/governance/p1a-design.md`（尤其 §1 跨批联动 / §5 验收 / §6 风险）、`docs/governance/p1-pre-batch-inventory.md`（§3 / §5.1 / §5.2 / §8 的 S3）、`docs/architecture/platform-positioning.md` §10.1 §10.2 §10.3 §10.4、`AGENTS.md`。

---

## 0. 已完成的自查（写规格前实际跑过的验证）

### 0.1 我实测过的数字与符号

| 引用对象 | 验证方式 | 结论 |
|---|---|---|
| 守卫现状 | `go run ./internal/governance/corehygiene/cmd/corehygiene` | `文件 496 违规 265 依赖边 20`；`status=PASS 基线违规=265 当前违规=265 基线依赖边=20 当前依赖边=20`；口径指纹 `9917e827358cac4f` |
| controlplane 违规 | 同上 `--by-file` + `awk` 求和 | **`files=17 violations=145`**，`awk` 独立求和 `sum=145` ✓ |
| 基线边 | `python3` 读 `core-hygiene-baseline.json` | 20 条边；`from=internal/controlplane` 的**恰好 11 条**（→bootstrap / cppadapter / csharpadapter / goadapter / javaadapter / jsadapter / phpadapter / pulsar / pyadapter / rustadapter / starrocks），`kind` 全为 `test` |
| `newRegistryWithBuiltins` | `grep -rn` | 定义在 `resolve_test.go:11`，内部 `bootstrap.Builtins()`（L13）；**消费点 3 个文件**：`resolve_test.go`(7 次) / `component_test.go`(4 次) / `discovery_report_test.go`(1 次) |
| `newBuiltinAdapterService` | `grep -rn` | 定义在 `adapter_service_test.go:12`；**消费点 3 个文件**：`adapter_service_test.go` / `adapter_handler_test.go` / `load_dimensions_exposure_test.go` |
| `doProgramJSON` / `newProgramTestEnv` | `grep -rn` | 均定义在 `program_handler_test.go`（L29 / L19）；`doProgramJSON` 被 `load_matrix_handler_test.go` 消费 |
| `externalStubAdapter` | `Read adapter_service_test.go:131-166` | 已实现**完整** `adapter.Adapter` 接口（12 个方法）⇒ 可直接当中性桩用，不必新写 |
| `programMeta` 的真实消费者 | `grep -rn "programMeta("` | 生产 2 处：**`runner.go:249`**、**`persist.go:377`**；定义 `programs.go:644-655`（内部遍历 `builtinPrograms()`）；测试 1 处（`programs_test.go:74`） |
| `builtinPrograms()` 的真实消费者 | `grep -rn "builtinPrograms()"` | 生产 4 处：`programs.go:114`（构造器）、`programs.go:649`（programMeta 内）、**`program_handler.go:668`**、**`program_handler.go:688`**（`SyncPrograms` 里调了**两次**）；测试 `program_handler_test.go`(6 次，全是 `len(builtinPrograms())` 求数量)、`programs_test.go`(4 次) |
| `Program.Name` 是否用户可见 | `Read programs.go:292-330` | `programDTO` L307 `Name: p.Name` ⇒ 写入 `Program.Name`（`dto.go:37` `json:"name"`）⇒ **`StarRocks 4.0.11（OLAP 数据库）` 确实是 API JSON 里的用户可见字段**（与简报一致） |
| `Program` DTO 字段 | `Read dto.go:35-68` | 含 `ID/Name/Language/Minimize/Status/Adapter/AdapterID/Workers/WarmupSeconds/ProgramType/SourceType/DomainAdapter/ContextConfig/Environments/BuildSpec/LoadMatrix/LoadDimensions/Builtin/CreatedAt/UpdatedAt` ⇒ **迁出测试可只用 DTO 断言，无需 `programDef`** |
| `Manifest` 是否参与契约哈希 | `grep Manifest freeze_hash.go freeze_contract.go contract_hash_v2.go` → 0 命中；`Read contract_hash_manifest_test.go` | **不参与**，且有守卫 `TestContractHashInputsExcludeManifest` 断言两套哈希输入里不许出现 Manifest/Dependencies。⇒ 给 Manifest 加字段不会影响缓存/回放（本文最终**不用**这条路，理由见 §2.1） |
| 守卫的禁止目标口径 | `Read deps.go:195-205` | 只禁 `internal/adapter/bootstrap` 与 `internal/adapter/*`（`sourceutil` 除外） |
| 守卫的扫描口径 | `Read naming.go:35-82` | `checkedPackages` 含 `internal/controlplane`（递归）；`exemptDirs` 含 `tests`（L73）与 `cmd`（L72）、`internal/adapter/bootstrap`（L67） |
| `Registry` 的导出 API 是否够测试迁出 | `grep "func (r *Registry)"` | `Resolve`/`Adapter`/`InvalidateResolutions`/`DomainCapabilities`/`Programs`/`ProgramInfo`/`AdapterManifest`/`Context`/`Discover`/`RegisterProgram`/`SetBuildSpec`/`GetBuildSpec`/`LoadMatrix` 全部导出；**未导出**：`supportsDomainOp` / `loadDimensionsOf` / `programMeta` / `builtinPrograms` / `programDef` / `r.registry` 字段 |
| `Runner` 的导出 API | `grep "func (r \*Runner) [A-Z]"` | `Create`(L212)/`Get`(L289)/`List`/`Cancel`/`Subscribe`/`EventHistory`/`Rerun`/`ResumeTask` 导出；**未导出**：`r.mu`/`r.tasks`/`r.brokers`/`r.execute` |
| 每个测试文件是否依赖包内未导出符号 | 逐文件 `grep`（`programDef\|builtinPrograms\|programMeta\|loadDimensionsOf\|supportsDomainOp\|r.mu\|r.tasks\|cpTestDB\|newProgramTestEnv\|doProgramJSON\|newMetaTestService\|installFakeGCDocker`） | 结果见 §3.2 的「包内符号」列，是本文分类的**直接依据**，非估算 |
| 构建 / vet | `CGO_ENABLED=0 go build ./...` / `go vet ./internal/controlplane ./internal/adapter` | 均 exit 0 |
| **改动前** controlplane 测试 | `go test ./internal/controlplane -count=1` | **`ok 26.736s`**（一次全绿，无 `-skip`）⇒ 本批 Tier A 的对照基线 |
| gofmt 现状（本批将触碰的文件） | `gofmt -l internal/controlplane/{programs,meta,resolve,environment_fingerprint,program_handler}.go` | **`environment_fingerprint.go` 不干净**（L183 附近注释改动后必须 `gofmt -w`）；其余 4 个干净 |

### 0.2 我对简报的 **3 处数字修正**（都是实测，不是估算）

| # | 简报说法 | 实测 | 影响 |
|---|---|---|---|
| 1 | 「16 文件 / 145 处」 | **17 文件 / 145 处**（守卫 `files=17`；简报正文的清单其实列了 17 项，只是小标题写错） | 无（改动范围不变，只是计数写对） |
| 2 | 「生产只有 3 个文件 14 处（programs.go 11、meta.go 2、resolve.go 1、environment_fingerprint.go 1）」 | **4 个文件 15 处**（11+2+1+1=15）；⇒ 测试侧是 **13 文件 130 处**，不是 120 | 无；但「13 测试 130 / 4 生产 15」是本文 §3 的分类依据，必须写对 |
| 3 | 「11 条边 / 11 个文件 import bootstrap」 | 边 11 条 ✓；但**违规文件 ∪ 造边文件 = 22 个**，不是 17：`e2e_real_program_test.go` / `program_handler_test.go` / `runner_serve_eval_test.go` / `runner_serve_gc_test.go` / `worker_capability_coverage_test.go` **文本违规为 0 但制造依赖边**（11 个造边文件里有 6 个同时有违规） | ⚠️ **本批真实文件范围 = 22 个测试文件 + 5 个生产文件 + 1 个基线**。漏掉那 5 个，边清不到 0（与 P1a §0.2 第 4 条同型） |

复核：`130 + 15 = 145` ✓；`265 − 145 = 120` ✓；`20 − 11 = 9` ✓（见 §6）。

---

## 1. 一句话结论

本批做三件事，按依赖顺序：

1. 把 `programs.go` 的**内置程序注册表外置**成「中性声明类型 + 由 Composition Root 注入」（S3 的正解，不是删产品名）；
2. 把 4 个生产文件里的 **15 处**文本清零（其中 11 处随第 1 件事自然消失）；
3. 把 22 个测试文件按「断言在验产品还是在验 Core」分成**迁出 9 个 / 留原地改桩 8 个 / 原地拆 3 个**（另有 `adapter_handler_test.go` 只改 helper 指向），使 `internal/controlplane` 的文本违规与依赖边同时归零。

---

## 2. 生产代码（S3 + 15 处）

### 2.1 内置注册表怎么外置：唯一方案 —— 中性声明类型 + 构造器注入

#### 为什么不能只是删产品名

`builtinPrograms()`（`programs.go:149-266`）返回的 `[]programDef` 是**真正的事实源**：`StarRocks 4.0.11（OLAP 数据库）` 经 `programDTO` L307 写进 `Program.Name`（`json:"name"`）⇒ 前端程序列表 + `GET /api/v1/programs/:id` 响应体里就是这串字。删掉它等于把内置的 starrocks 程序删掉，`Resolve("starrocks")` 会变成「未知程序」，**11 个测试文件 + 前端 + `/programs/starrocks/…` 路由全断**。

所以只能「搬」，且必须满足三条：

1. Core 里 0 个产品 token；
2. `Program.Name` 的**取值逐字不变**（对外 JSON 零变化）；
3. 新增第 3 个组件时 Core 变更文件数 == 0（positioning §10.3）。

#### 四个候选，为什么选 (d)

| 方案 | 判定 |
|---|---|
| (a) 留在 `builtinPrograms()`，把 `Name` 改成中性串（`"OLAP 数据库"`） | **不成立**：`Name` 是用户可见展示名，改成中性串是**改产品语义**（用户看到的名字变了），且 `ID: "starrocks"` / `AdapterID: "starrocks-adapter"` 仍是 8 处违规。 |
| (b) 写进 `adapter.Manifest`（`Manifest.Programs []ProgramDeclaration`） | **不采纳**：`Name: "StarRocks 4.0.11（OLAP 数据库）"` 是**固定版本的样本**，而 positioning §10.4 明令「Adapter 不能假设某个固定版本的产品，Sample 与 Adapter 必须分离」。把版本号钉进 Adapter 的 manifest 就是把 Sample 塞进 Adapter。（技术上可行：`Manifest` 不参与任何契约哈希，已实测。但**语义上违反 §10.4**，故否。） |
| (c) 落成配置文件（`demo/targets/*.json`）在启动时读 | **不采纳**：多一个运行时失败面（文件缺失/解析失败 ⇒ 内置程序消失），而内置程序今天是**编译期事实**。且仓库现有 `demo/targets/` 是 Python 示例，不是平台程序目录。 |
| **(d) 中性声明类型放 `internal/adapter`，产品包各出一个声明，`bootstrap` 汇总，`main.go` 注入构造器** | **采纳。** 版本号与展示名留在**产品包**（`internal/adapter/starrocks/`、`pulsar/`，positioning 允许）；`bootstrap` 是 Composition Root（`naming.go:67` 已豁免）；Core 只认一个中性结构体。新增第 3 个组件时：加 `internal/adapter/nginx/programs.go` + `bootstrap.Programs()` 一行，**Core 文件 0 变更** ✓ |

> 顺带说明为什么**不做成 `Registry` 上的可变字段 + setter**：`NewRegistryWithAdapters` 之后才能注入的形态，会让「忘了注入」成为静默失败（程序消失，而非启动报错）。做成构造器参数则**必须显式传**，且 `bootstrap.Programs()` 与 `bootstrap.Instances()` 同文件相邻，配合 §2.2 的漂移守卫可以在测试里钉死「每个 domain adapter 都有程序声明」。

#### 具体改动（逐个文件、可照抄）

**新文件 `internal/adapter/program_decl.go`（全文）**

```go
package adapter

// ProgramDecl 是「随平台一起出厂的可优化程序」的**中性声明**（P1b）。
//
// # 为什么它不在 Core
//
// 内置程序表原来写死在 internal/controlplane/programs.go 的 builtinPrograms() 里，
// 其中若干条是**具体产品**（含版本号与展示名）。Core 不得出现产品名
// （platform-positioning §10.1），而这类声明的正确归属是：
//
//	产品/样本声明  → 该产品自己的 adapter 包（internal/adapter/<product>/）
//	汇总与接线     → Composition Root（internal/adapter/bootstrap）
//	消费与组装     → Core（本结构体是 Core 唯一认识的中性形态）
//
// # 为什么字段只有这 8 个
//
// 本结构体只为「领域型（distributed）内置程序」服务 —— 语言 demo 全部留在
// Core 的 builtinPrograms()（它们不含产品名，且带 BuildSpec/Environments/
// ContextConfig 等大量字段）。因此这里只声明产品侧真正会填的字段，
// 不做 programDef 的镜像：多一个字段就必须有生产者与消费者（AGENTS.md）。
//
// 消费点：controlplane.NewRegistryWithAdapters（组装成 programDef，Builtin=true）。
// 生产者：starrocks.DefaultProgram、pulsar.DefaultProgram。
type ProgramDecl struct {
	// ID 是程序 ID（URL 路径 / DB 主键 / 前端路由都用它，一旦发布不可改）。
	ID string
	// Name 是展示名（GET /api/v1/programs 的 name 字段）。
	Name string
	// Language 是展示语言（"C++"/"Java"），由 controlplane 归一化后解析语言 Adapter。
	Language string
	// AdapterID 是程序的主 Adapter（真实已注册 ID，供负载维度查找）。
	AdapterID string
	// DomainAdapter 是领域 Adapter ID（非空即「领域型程序」）。
	DomainAdapter string
	// Minimize 是默认优化目标指标（越小越好）。
	Minimize []string
	// ProgramType 是 service/cli/distributed。
	ProgramType string
	// SourceType 是 binary/docker/source。
	SourceType string
}
```

**`internal/adapter/starrocks/programs.go`（新文件，全文）**

```go
package starrocks

import "rsi-platform/internal/adapter"

// DefaultProgram 返回 StarRocks 的内置程序声明（随平台出厂）。
//
// # 为什么声明放在这里而不是 Core
//
// 展示名里的版本号（4.0.11）是**样本口径**，属本包（platform-positioning §10.4：
// Adapter 与 Sample 分离，固定版本只能写在 Adapter/样本侧，不得回污 Core）。
//
// # 消费点
//
// internal/adapter/bootstrap.Programs → cmd/rsi-web/main.go 注入
// controlplane.NewRegistryWithAdapters → 成为 /api/v1/programs 里的一条内置程序。
func DefaultProgram() adapter.ProgramDecl {
	return adapter.ProgramDecl{
		ID:            "starrocks",
		Name:          "StarRocks 4.0.11（OLAP 数据库）",
		Language:      "C++",
		AdapterID:     "starrocks-adapter",
		DomainAdapter: "starrocks-adapter",
		Minimize:      []string{"query_latency_ms", "base_compaction_cost_time_ms"},
		ProgramType:   "distributed",
		SourceType:    "docker",
	}
}
```

**`internal/adapter/pulsar/programs.go`（新文件，全文）** 同构：

```go
return adapter.ProgramDecl{
	ID:            "pulsar",
	Name:          "Pulsar 4.0.2（消息队列）",
	Language:      "Java",
	AdapterID:     "pulsar-adapter",
	DomainAdapter: "pulsar-adapter",
	Minimize:      []string{"latency_ms", "msg_backlog"},
	ProgramType:   "distributed",
	SourceType:    "docker",
}
```

> ⚠️ 两个 `Name` 字符串必须**逐字照抄**现在的 `programs.go:263/264`（含全角括号与空格），否则对外 JSON 变化（§6.5 有 diff 判据）。

**`internal/adapter/bootstrap/programs.go`（新文件，全文）**

```go
package bootstrap

import "rsi-platform/internal/adapter"

// Programs 返回随平台出厂的内置程序声明（领域型）。
//
// # 为什么与 Instances() 分开放、但必须放在同一个包里
//
// Instances() 决定「注册哪些 Adapter」，Programs() 决定「出厂哪些程序」——
// 两者必须一致：有 domain Adapter 而没有对应程序，前端列表里就少一条；
// 有程序而没有 Adapter，Resolve 会报「解析领域适配器失败」。
// 放在同一个包，是为了让 programs_test.go 的漂移守卫（见下）能同时看见两者。
//
// # 消费点
//
// cmd/rsi-web/main.go → controlplane.NewRegistryWithAdapters(..., bootstrap.Programs()...)
func Programs() []adapter.ProgramDecl {
	return []adapter.ProgramDecl{
		starrocks.DefaultProgram(),
		pulsar.DefaultProgram(),
	}
}
```

配套守卫（新增 `internal/adapter/bootstrap/programs_test.go`，**这是本设计的机械闭环，不是可选项**）：

```go
// TestEveryDomainAdapterDeclaresProgram 断言「每个领域 Adapter 都有程序声明」。
//
// 没有它，新增一个 domain Adapter 时最容易漏的就是 Programs() 里那一行 ——
// 症状是「适配器注册成功、能力清单都对，但程序列表里没有它」，属于静默缺失。
func TestEveryDomainAdapterDeclaresProgram(t *testing.T) {
	declared := map[string]bool{}
	for _, d := range Programs() {
		if d.DomainAdapter == "" {
			t.Fatalf("Programs() 里 %s 未声明 DomainAdapter", d.ID)
		}
		declared[d.DomainAdapter] = true
	}
	for _, m := range Builtins().List() {
		if m.Type != adapter.AdapterTypeDomain {
			continue
		}
		if !declared[m.AdapterID] {
			t.Errorf("领域 Adapter %s 没有对应的内置程序声明（补 bootstrap.Programs）", m.AdapterID)
		}
	}
}
```

**`internal/controlplane/programs.go` 的 5 处改动**

1. **构造器加变参**（`programs.go:109`）：

```go
// NewRegistryWithAdapters 注入 adapter.Registry（唯一事实源）与出厂程序声明。
//
// extra 是 Composition Root 声明的领域型内置程序（见 adapter.ProgramDecl）。
// 为什么用变参：Core 只提供「接收能力」，不规定调用方有没有领域程序 ——
// 无领域程序的部署（纯语言 demo）与 9 个既有测试调用点都无需改动。
func NewRegistryWithAdapters(workDir, demoBin string, areg *adapter.Registry, extra ...adapter.ProgramDecl) *Registry {
	if areg == nil {
		areg = adapter.NewRegistry()
	}
	now := time.Now().UTC()
	builtins := append(builtinPrograms(), programDefsFromDecls(extra)...)
	// …（原有 buildSpecs 组装代码不变，只把 builtinPrograms() 换成 builtins）
}
```

2. **新增组装函数**（放在 `builtinPrograms` 之后，紧邻）：

```go
// programDefsFromDecls 把 Composition Root 的程序声明转成 programDef。
//
// 只做字段搬运，不做任何校验：声明的 AdapterID / DomainAdapter 是否已注册，
// 由调用方（Composition Root 的漂移守卫）与运行期的 Resolve 负责。
// 刻意不在这里 import 任何具体 Adapter，也不认识任何具体 ID。
//
// 消费点：NewRegistryWithAdapters。
func programDefsFromDecls(decls []adapter.ProgramDecl) []programDef {
	out := make([]programDef, 0, len(decls))
	for _, d := range decls {
		out = append(out, programDef{
			ID:            d.ID,
			Name:          d.Name,
			Language:      d.Language,
			AdapterID:     d.AdapterID,
			Minimize:      d.Minimize,
			ProgramType:   d.ProgramType,
			SourceType:    d.SourceType,
			DomainAdapter: d.DomainAdapter,
		})
	}
	return out
}
```

3. **`builtinPrograms()` 删掉两条产品条目**（`programs.go:263-264`），并把函数头注释 L141-148 补一句：

```
//   - 这里**只放语言类示例程序**：领域型（distributed/docker）内置程序由
//     Composition Root 通过 adapter.ProgramDecl 注入（platform-positioning §10.1/§10.4）。
//     把产品条目加回本函数会让守卫立刻变红。
```

4. **新增 `builtinDefs()`**（`SyncPrograms` 的取数口，见 §2.2）：

```go
// builtinDefs 返回当前注册表里全部内置程序的副本（含注入的领域程序）。
//
// 为什么不能再用 builtinPrograms()：注入的程序不在那个函数里，
// 用它会漏掉领域程序（落库/回填 BuildSpec 都会失效）。
// 取内存态而非重新构造，是因为「代码是事实源」的那份代码已经在上面的构造里执行过了。
func (r *Registry) builtinDefs() []programDef {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]programDef, 0, len(r.programs))
	for i := range r.programs {
		if r.programs[i].Builtin {
			cp := r.programs[i]
			out = append(out, cp)
		}
	}
	return out
}
```

5. **删掉 `programMeta`**（`programs.go:644-655`）与它的两个调用点改用导出方法（§2.2）。

**`cmd/rsi-web/main.go`（`L330`）**

```go
reg := controlplane.NewRegistryWithAdapters(projectRoot(), demoBin, areg, bootstrap.Programs()...)
```

#### 对外契约：`Program.Name` 逐字不变

`programDTO`（`programs.go:292-330`）把 `p.Name → Program.Name`、`p.AdapterID → Program.AdapterID`、`p.DomainAdapter → Program.DomainAdapter` 原样搬。注入声明的 8 个字段与原来两条字面量**一一对应**，其余字段（`BuildSpec`/`Environments`/`LoadMatrix`/`ContextConfig`）原本就是 nil。⇒ **`GET /api/v1/programs` 与 `/programs/:id` 的响应体字节级不变**。

### 2.2 ⚠️ 两处「改了它必须连带改」的内部消费者（**不在违规清单里，漏了就是静默回归**）

这两处是本批最容易被漏掉的：它们不含产品 token，守卫看不见，但**不一起改就会静默改变产品程序的行为**。

**（1）`SyncPrograms` 里两次 `builtinPrograms()`**（`program_handler.go:668`、`:688`）

`SyncPrograms` 负责把内置程序幂等落库 + 用 DB 回填 `environments` / `build_spec`。它现在遍历的是**代码里的字面量函数**，注入的程序不在其中 ⇒ 后果：

- 全新 DB 上 `starrocks` / `pulsar` **不再落库**；用户给它们配的容器环境无法持久化；
- `builtinSpecs` 回填表里没有它们（当前它们 `BuildSpec == nil`，所以今天无可见差异，但一旦将来给领域程序加 BuildSpec 就会静默丢）。

改法（两处都是同一替换）：

```go
for _, def := range reg.builtinDefs() {          // 原 builtinPrograms()
```

**（2）`programMeta` 只查 `builtinPrograms()`**（`programs.go:649`）

`programMeta(id)` 被 `runner.go:249`（`Create` 落库时取 program_type/source_type）与 `persist.go:377`（`SaveBuildSpec`）调用。它遍历 `builtinPrograms()` ⇒ 外置后 `programMeta("starrocks")` 返回 `("","")`，**任务落库的 program_type 从 `distributed` 变成空**。这是产品数据污染，且不会红。

**唯一改法：删掉 `programMeta`，两处改用已有的导出方法**（`(*Registry).ProgramType` / `(*Registry).SourceType`，`programs.go:401` / `:393`）：

| 位置 | 现在 | 改成 |
|---|---|---|
| `runner.go:249` | `pt, st := programMeta(req.ProgramID)` | `pt, st := r.reg.ProgramType(req.ProgramID), r.reg.SourceType(req.ProgramID)` |
| `persist.go:376-382` | `func (p *Persister) SaveBuildSpec(programID, name string, spec *adapter.BuildSpec) error` 内 `pt, st := programMeta(programID)` | 签名改为 `SaveBuildSpec(programID, name, programType, sourceType string, spec *adapter.BuildSpec) error`，函数体直接用参数 |
| `main.go:978`（唯一调用点，已 grep 确认） | `persister.SaveBuildSpec(id, reg.Name(id), spec)` | `persister.SaveBuildSpec(id, reg.Name(id), reg.ProgramType(id), reg.SourceType(id), spec)` |

> **行为变化（有意、且是修正）**：`programMeta` 只认内置程序，用户注册的程序会拿到空 program_type/source_type；改用 Registry 后用户程序也拿得到真值。这是修好一个潜在缺陷，不是回归。记在 §7 R3。

### 2.3 生产文件 15 处的逐处改法

#### `programs.go`（11 处：注释 3 + 字符串 8）

| 行 | 处理 |
|---|---|
| L31 | `DomainAdapter string  // 可选：领域 Adapter ID（如 "starrocks-adapter"）` → `（如 "svc-domain-adapter"）` |
| **L263** | **整条删掉**（4 处 token 随之消失），内容迁到 `starrocks/programs.go` |
| **L264** | **整条删掉**（4 处），内容迁到 `pulsar/programs.go` |
| L376 | `// Language 返回程序主语言（go-demo=Go、starrocks=C++、pulsar=Java）。` → `（go-demo=Go、cpp-demo=C++、java-demo=Java）` |

L376 的论旨是「语言来自声明而不是猜」，举例换成同仓库里真实存在的语言 demo，语义不变、信息不减。

#### `meta.go`（2 处，全注释，都在 L219-220 同一句）

```
// P0 只回放 SourceType==binary 的工件：docker 型 domain（starrocks/pulsar）不纳入，
```
→
```
// P0 只回放 SourceType==binary 的工件：docker 型 domain（多节点服务型目标）不纳入，
```

**不迁走任何事实**：真正的判定由同段下一行 `artifacts := s.recorder.ListBySourceType("binary")` 承载，注释只是解释动机。哪个产品是 docker 型由 `SourceType` 字段本身表达。

#### `resolve.go`（1 处，L58，注释）

```
// 一个 Adapter 状态变化会同时影响多个程序（如停用 cpp-adapter 影响 cpp-demo 与 starrocks），
```
→
```
// 一个 Adapter 状态变化会同时影响多个程序（如停用 cpp-adapter 影响 cpp-demo 与其它 C++ 程序），
```

**不迁走任何事实**：这是「为什么要全量清空缓存」的论证，论旨是**一个 Adapter 被多个程序共享**，与具体产品无关。

#### `environment_fingerprint.go`（1 处，L183，注释）

```
// 节点 4 采集的是「外部服务依赖」（Pulsar/DB…），
```
→
```
// 节点 4 采集的是「外部服务依赖」（消息中间件/数据库…），
```

> 该文件**当前 gofmt 不干净**（§0.1 实测）⇒ 改完必须 `gofmt -w`，否则 §6.4 判据不过。

---

## 3. 测试文件：22 个的逐文件分类

### 3.1 判据（沿用 P1-pre §5.1，加一条结构判据）

**J1（内容判据）** 断言里出现**具体产品名**（`starrocks`/`pulsar`）或**产品适配器 ID**（`starrocks-adapter`/`pulsar-adapter`）⇒ 验的是产品 ⇒ **迁出**。
**J2（结构判据）** 用例**必须**有真实 Adapter 实例才能成立（真机 e2e / 真实 `ApplyConfiguration` / 真实 serve 链）⇒ **迁出**（因为「Core 不得依赖具体 Adapter」是结构约束，不是文案约束；留在 Core 就只能靠桩，桩会让断言变空）。
**J3（可行性判据）** 若文件依赖**包内未导出符号**（`programDef` / `r.tasks` / `r.execute` / `programMeta` / `loadDimensionsOf`…），则**不能整体迁出**（Go 包边界）⇒ 走「留 + 改桩」或「拆」。
优先级：**J3 > J2 > J1**（J3 是硬约束）。

### 3.2 逐文件结论表

「包内符号」列来自 §0.1 的逐文件 grep，是 J3 的判定证据。

| # | 文件 | 违规 | 造边 | 包内符号 | 判定 | 落地 |
|---|---|---:|---|---|---|---|
| 1 | `resolve_test.go` | 28 | ✓ | `r.registry`（可绕：把 `areg` 留在测试里） | **迁** | `tests/controlplanewiring/resolve_test.go`；**自带 `newRegistryWithBuiltins`** |
| 2 | `discovery_report_test.go` | 20 | — | 无 | **迁** | 同包；用 #1 的 helper |
| 3 | `programs_test.go` | 15 | ✓ | `programDef`/`builtinPrograms()`/`programMeta()` | **迁（整体，重写为 DTO 断言）** | 同包；`programDef`→`Registry.Programs()` DTO；`programMeta` 已删（§2.2）⇒ 改用 `Program.ProgramType/SourceType` |
| 4 | `plugin_registry_e2e_test.go` | 14 | ✓ | `cpTestDB`（同包 `testmain_test.go`，靠 `TestMain` 装配） | **留 + 改桩** | 见 §3.9（判定理由：它验的是「status 落库 + 重启覆盖内存态」，Adapter 身份只是键；迁出就要在 `tests/` 里复制 `TestMain`+DB 顾问锁，代价远大于收益） |
| 5 | `load_dimensions_exposure_test.go` | 8 | — | `programDef`/`newProgramTestEnv`（仅 1 处，可重写） | **迁** | 同包；**自带 bootstrap 版 `newBuiltinAdapterService`** |
| 6 | `dependency_observer_e2e_test.go` | 6 | ✓(直连产品包) | 无 | **迁** | 同包（原样搬，只改 `package` 行） |
| 7 | `builtin_program_config_validation_test.go` | 2 | ✓ | 无 | **迁** | 同包（J2：它验的是真实 `ApplyConfiguration`，桩会让它变空） |
| 8 | `adapter_service_test.go` | 1 | ✓ | `cpTestDB` | **留 + 改桩** | 见 §3.3 |
| 9 | `load_matrix_handler_test.go` | 16 | — | `programDef`/`doProgramJSON`/`newProgramTestEnv`/`loadDimensionsOf`/`programRecordFromDef` | **拆** | §3.4 |
| 10 | `component_test.go` | 15 | — | `supportsDomainOp` | **拆** | §3.5 |
| 11 | `meta_test.go` | 3 | — | `newMetaTestService`（同文件内定义，自洽） | **留 + 改桩** | §3.6 |
| 12 | `dto_qualification_test.go` | 1 | — | 无 | **留 + 改桩** | §3.6 |
| 13 | `n14_rollback_context_test.go` | 1 | — | 无 | **留 + 改桩** | §3.6 |
| 14 | `program_handler_test.go` | 0 | ✓ | `newProgramTestEnv`/`doProgramJSON`（同文件内定义） | **留 + 改桩** | §3.7 |
| 15 | `runner_serve_eval_test.go` | 0 | ✓ | `r.mu`/`r.tasks`/`installFakeGCDocker` | **拆** | §3.8 |
| 16 | `runner_serve_gc_test.go` | 0 | ✓ | `r.mu`/`r.tasks`/`installFakeGCDocker` | **留 + 改桩** | §3.7 |
| 17 | `worker_capability_coverage_test.go` | 0 | ✓ | 无 | **迁** | 同包（J2：它断言的是真实内置 Adapter 集合的 `manifest.Language` 事实） |
| 18 | `e2e_real_program_test.go` | 0 | ✓ | 无 | **迁** | 同包；改走 `Runner.Create`/`Runner.Get`（导出） |
| — | `adapter_handler_test.go` | 0 | — | 用 `newBuiltinAdapterService` | **留（改 helper 指向）** | §3.7 |
| — | `meta_replay_notice_test.go` 等 | 0 | — | — | **不动** | — |

**计数校验**（17 个违规文件 + 5 个零违规造边文件 = 22）：

- **迁出 9 个文件**：#1 `resolve_test` / #2 `discovery_report_test` / #3 `programs_test` / #5 `load_dimensions_exposure_test` / #6 `dependency_observer_e2e_test` / #7 `builtin_program_config_validation_test` / #17 `worker_capability_coverage_test` / #18 `e2e_real_program_test` + #15 的 1 个真机用例。
- **原地拆 3 个文件**：#9 `load_matrix_handler_test` / #10 `component_test` / #15 `runner_serve_eval_test`。
- **留 + 改桩 8 个文件**：#4 `plugin_registry_e2e_test` / #8 `adapter_service_test` / #11 `meta_test` / #12 `dto_qualification_test` / #13 `n14_rollback_context_test` / #14 `program_handler_test` / #16 `runner_serve_gc_test` + `adapter_handler_test.go`（只改 helper 指向）。
- 逐条核对：`9 + 3 + 8 + 1(adapter_handler，不在 17/22 内) = 21`，加上原封不动的 `meta_replay_notice_test.go` 等 ⇒ 22 个在册文件全部有归属 ✓

> **迁移包刻意不碰数据库**：唯一需要 PostgreSQL 的用例（`plugin_registry_e2e_test.go`）被判定为「留 + 改桩」，因此 `tests/controlplanewiring` **不需要** `TestMain`、不需要复制 `cpTestDB`、也不需要复制 DB 顾问锁（`acquireTestDBLock`）。这是本批在 §4.3 上省掉的最大一块风险。

### 3.3 `adapter_service_test.go`（1 处）—— 留 + 改桩

**为什么留**：它验的是 `AdapterService.List/Get/SetStatus` 的**过滤与状态语义**（Core 治理逻辑），产品只是数据源 —— 正是 P1-pre §5.1 的「通用行为测试，改成注入桩」。

**改法**：

| 行 | 现在 | 改成 |
|---|---|---|
| L12-14 | `func newBuiltinAdapterService() *AdapterService { return NewAdapterService(bootstrap.Builtins(), nil) }` | 改名 **`newStubAdapterService(t *testing.T)`**，体为 `NewAdapterService(stubAdapterRegistry(t), nil)` |
| L22 | `if want := len(bootstrap.Instances()); …` | `if want := len(stubAdapterRegistry(t).List()); …` |
| L30-31 | `Type: "domain"` 期望 2；注释含 `starrocks-adapter` | 桩集合固定为 **3 个语言 + 1 个领域**，期望改为 1；注释改 `// language=cpp 命中 cpp-adapter 与 stub-domain-adapter（Language 归一匹配）。` |
| L33 | `language=cpp` 期望 2 | 保持 2（桩里放 `stub-domain-adapter` 且 `Language: "cpp"`）⇒ **归一匹配语义的断言强度不变** |
| L36 / L177 | `bootstrap.Builtins()` | `stubAdapterRegistry(t)` |
| 全文 | `"go-adapter"`（多处） | `"stub-lang-adapter"` |
| L131-166 `externalStubAdapter` | 定义 | **抽到共享桩文件**（§4.4） |

**产品事实去哪了**：`type=domain ⇒ 2`、10 个内置 Adapter 的维度数，由 §3.2 #5/#17 迁出的真实用例继续钉住（`load_dimensions_exposure_test.go` 逐个断言 10 个 Adapter 的维度数、`worker_capability_coverage_test.go` 断言语言集合）。**覆盖没有降低，只是换了负责人。**

### 3.4 `load_matrix_handler_test.go`（16 处）—— 拆

**拆线**：按「是否用到包内未导出符号 + 是否断言产品事实」。

**迁出（新文件 `tests/controlplanewiring/load_matrix_handler_test.go`）** —— 6 个用例：`TestLoadMatrixGeneratedFromAdapterDimensions`(L29) / `…Explicit`(L85) / `…BadKey`(L113) / `…BadWeight`(L129) / `…Empty`(L146) / `…None`(L157)。
它们只需要 `NewProgramHandler` + `ProgramRequest` + `reg.AdapterManifest` + `reg.ProgramInfo`（全导出）⇒ 迁出可行。必须**自带一份 `doProgramJSON`**（原定义在 `program_handler_test.go:29`，留侧不能跨包调用；10 行 gin helper，允许重复）。

**留原地（原文件，重命名为 `load_matrix_persistence_test.go` 或保留文件名）**：
- `TestLoadMatrixPersistenceRoundTrip`(L172)、`TestLoadMatrixPersistenceEmpty`、`TestLoadDimensionsOfUnknownAdapter`(L232)、`TestProgramLoadMatrixGoAdapter` —— 全用 `programDef`/`loadDimensionsOf` ⇒ 必须留。
- L178 `AdapterID: "starrocks-adapter"` → `"svc-domain-adapter"`（持久化往返与 ID 取值无关）。
- L233 `loadDimensionsOf(nil, "starrocks-adapter")` → `loadDimensionsOf(nil, "svc-adapter")`（断言的是「registry 为 nil ⇒ 返回 nil」，ID 无关）。
- `timeZeroForTest` 留在原文件。

### 3.5 `component_test.go`（15 处）—— 拆

**迁出（`tests/controlplanewiring/component_test.go`）**：`TestDomainCapabilitiesStarRocks`(L7) / `TestDomainCapabilitiesPulsar`(L29) / `TestSupportsDomainOpDispatch`(L59)。它们断言 6/8 项**产品专属的能力名、Label、Description** 与跨产品负例 ⇒ J1。

**必须做的等价改写**：`TestSupportsDomainOpDispatch` 调了 `r.supportsDomainOp`（未导出）。改写为等价导出面：

```go
// 原：r.supportsDomainOp(sr.DomainAdapter, "collect_backlog_metrics") == false
// 新：能力清单里根本不出现该 op（等价，且更强：不只看 bool，还看清单）
names := map[string]bool{}
for _, c := range r.DomainCapabilities("starrocks") { names[c.Name] = true }
if names["collect_backlog_metrics"] {
	t.Errorf("starrocks 能力清单不应包含 collect_backlog_metrics")
}
```

**留原地（`component_test.go`，零 token）**：`TestDomainCapabilitiesDemoNil`(L50) + **新增**下面这个通用负例（它是本批对 P1a §2.4 不变量的**新家**，不可省）：

```go
// TestSupportsDomainOpRejectsUndeclaredOp 用**中性**领域 Adapter 钉住 P1a 的核心不变量：
// 「实现了 DomainOperationInvoker ≠ 支持所有 op」，支持集合只能由 Adapter 自己的
// Manifest.DomainOperations 回答（决策 D4）。产品侧的同型断言见 tests/controlplanewiring。
func TestSupportsDomainOpRejectsUndeclaredOp(t *testing.T) {
	r := newStubRegistry(t) // 见 §4.4：含一个声明了 1 个 op 的桩领域 Adapter
	res, err := r.Resolve("stub-domain-program")
	// …断言 declared op 为 true、未声明的 op 为 false
}
```

### 3.6 三个「注释/文案级」文件 —— 留 + 改桩

**`meta_test.go`（3 处）**：`TestRunIterationFiltersDockerArtifacts` 构造 `replay.CaptureSpec{ProgramID:"starrocks", AdapterID:"starrocks-adapter", SourceType:"docker"}`，断言「docker 工件不进 P0 回放」。断言与产品无关（只与 `SourceType` 有关）⇒

| 行 | 改成 |
|---|---|
| L262 | `// docker 工件（多节点服务型目标）不应被纳入 P0 回放任务集。` |
| L265 | `ProgramID: "svc-docker-program"` |
| L266 | `AdapterID: "svc-domain-adapter"` |

**`dto_qualification_test.go`（1 处，L64）**：`Reason: "…另有 1 条未做探测（starrocks-be）"` → `（svc-be）`。断言是「qualification reason 原样透出」，ID 取值无关。

**`n14_rollback_context_test.go`（1 处，L23，注释）**：`（csharp、读回 admin values 的 pulsar）` → `（csharp、读回远端配置的服务端）`。

### 3.7 三个「零违规但造边」的留侧文件

**`program_handler_test.go`**（`newProgramTestEnv` 定义于此）

| 改动 | 内容 |
|---|---|
| L19-27 `newProgramTestEnv` | `bootstrap.Builtins()` → `stubAdapterRegistry(t)`；**不注入** `ProgramDecl` ⇒ `len(reg.Programs()) == len(builtinPrograms()) == 9`，因此 L337/L387/L461/L498/L529/L582 的 6 处 `len(builtinPrograms())` 断言**一行不改** ✓ |
| L60 / L116 / L350 / L353 `"go-adapter"` | → `"stub-lang-adapter"` |
| L215 `"not-exists-adapter"` | 不变（本就是负例） |

**`runner_serve_gc_test.go`**：L80/L121 `bootstrap.Builtins()` → `stubAdapterRegistry(t)`；程序 `go-demo` 需要一个 `Language: "go"` 的语言 Adapter ⇒ 桩集合里必须有它（§4.4 已含）。其余（假 docker、`r.mu`、`r.execute`）不动。

**`adapter_handler_test.go`**：只把 `newAdapterTestRouter`（L14）里的 `newBuiltinAdapterService()` 换成 `newStubAdapterService(t)`，断言里 `"go-adapter"` → `"stub-lang-adapter"`（`go-adapter` 是桩集合里的语言 Adapter，改名后语义不变：验的是「处理器能按 ID 返回 DTO」）。

### 3.8 `runner_serve_eval_test.go`（零违规，造边）—— 拆

- **留（6 个确定性用例）**：`TestReleaseTaskServeResources*`(L103/116/128) / `TestExecuteEmitsServeDispatchConflict`(L148) / `TestExecuteInjectsServeRunnerOnFallbackPath`(L182) / `TestExecuteInjectsServeRunnerOnLLMPath`(L215) / `TestExecuteOnceModeEmitsReason`(L242)。改法：`bootstrap.Builtins()` → `stubAdapterRegistry(t)`。桩里必须有一个**声明了 `ServeEndpoint` 的 Adapter**（serve 三重条件之一），否则这几个用例会静默退化成 once 路径而**仍然通过** —— 这是本批最危险的改桩，验收要求见 §6.7(b)。
- **迁出（1 个真机用例）**：`TestRealServeModeActivatesThroughControlplane`(L322) → `tests/controlplanewiring/real_serve_eval_test.go`，改写为用**导出 API** 驱动：`NewRunner(reg, nil, nil, nil)` + `r.Create(CreateTaskRequest{...})`（`runner.go:212`）+ 轮询 `r.Get(taskID)`（`:289`）+ `r.EventHistory`（`:494`）。`RSI_REAL_DOCKER` 门禁与全部断言**逐条保留**（serve 指标名 `latency_p99_ms`/`throughput`/`cpu_seconds`、缺 `latency_ms`、事件含「serve 长驻」、无 `ReasonNoServeRunner`、收尾无残留容器）。
  - 为什么改写成 `Create` 而不是保留 `r.execute`：`r.execute` 未导出；`Create` 是**生产入口**，改写后这条用例的证据强度上升（它现在验的是「用户点一下能跑通」）。

### 3.9 `plugin_registry_e2e_test.go`（14 处，造边）—— 留 + 改桩

它验的是一条**状态机**：`SyncFromRegistry` 落库 → 停用 → `Resolve` 降级 → 缓存失效 → 「重启」（重建内存态 + 再 Sync）读回 status → 重新启用恢复。断言里出现 `starrocks` / `starrocks-adapter`，但它们在这里只是**键**（哪个 Adapter 被停用与被解析），产品身份不参与语义。

| 行 | 现在 | 改成 |
|---|---|---|
| L30 / L76 | `areg := bootstrap.Builtins()` / `areg2 := …` | `areg := stubAdapterRegistry(t)` / `areg2 := stubAdapterRegistry(t)` |
| L36 | `len(bootstrap.Instances())` | `len(stubAdapterRegistry(t).List())` |
| L51/52/62/63 | `reg.Resolve("starrocks")` | `reg.Resolve("stub-domain-program")` |
| L56/71/81/83/87 | `"starrocks-adapter"` | `"stub-domain-adapter"` |
| L67 | `reg.Resolve("go-demo")` | 不变（`go-demo` 是 Core 的语言 demo，无产品名） |
| L50（`NewRegistryWithAdapters(t.TempDir(), t.TempDir(), areg)`） | 三参 | **必须加** `stubProgramDecls()...`（否则 `stub-domain-program` 不存在，`Resolve` 直接报「未知程序」而不是「领域适配器被停用」—— 两者错得很像，会让用例假绿） |

**产品事实去哪了**：「停用一个领域 Adapter 会不会让程序解析失败」是 Core 语义（`Resolve` 的 `Primary` 规则），与哪个产品无关；「内置集合由哪 10 个 Adapter 组成」由 §3.2 #5 / #17 的迁出用例继续钉住。



---

## 4. 共享测试辅助函数（简报 Q2）

### 4.1 `newRegistryWithBuiltins`（`resolve_test.go:11`）—— **整体迁走，不做双份**

三个消费点（`resolve_test.go` / `component_test.go` / `discovery_report_test.go`）**全部迁出**到同一个包 `tests/controlplanewiring` ⇒ 函数跟着走，**不存在「迁走后另外两个文件编译失败」**。

迁走后函数体只加一个参数（注入产品声明）：

```go
package controlplanewiring

// newRegistryWithBuiltins 构造已注册全部内置 Adapter + 全部出厂程序声明的 Registry。
//
// 这里允许（也必须）import bootstrap：本包是产品接线验收层（见 doc.go）。
// 注意：迁出包必须用限定名 controlplane.*（不再有包内可见性）。
func newRegistryWithBuiltins(t *testing.T) *controlplane.Registry {
	t.Helper()
	return controlplane.NewRegistryWithAdapters(t.TempDir(), t.TempDir(),
		bootstrap.Builtins(), bootstrap.Programs()...)
}
```

> ⚠️ 迁出后所有 `Registry` / `ProgramRequest` / `AdapterService` / `DiscoveryReport` / `DomainCapability` / `NewProgramHandler` / `Runner` / `Task` / `CreateTaskRequest` 都要写 `controlplane.` 前缀；`programDef` 等未导出类型**不再可用**（这就是 §3.2 用 J3 排除它们的原因）。

剩余在 `internal/controlplane` 里的 `component_test.go`（`TestDomainCapabilitiesDemoNil`）**不用它**，改用 §4.4 的 `newStubRegistry(t)`。

### 4.2 `newBuiltinAdapterService`（`adapter_service_test.go:12`）—— **必须拆两份**

这是本批**唯一需要拆两份**的 helper，原因：消费点被拆到了两侧。

| 侧 | 文件 | 定义 |
|---|---|---|
| 留侧（`internal/controlplane`） | `adapter_service_test.go` 内改为 `newStubAdapterService(t)` → `NewAdapterService(stubAdapterRegistry(t), nil)` | 供 `adapter_service_test.go` 与 `adapter_handler_test.go` |
| 迁侧（`tests/controlplanewiring`） | `newBuiltinAdapterService()` → `controlplane.NewAdapterService(bootstrap.Builtins(), nil)`，定义在迁出的 `load_dimensions_exposure_test.go` 里 | 只供该文件（它断言的是**真实 10 个内置 Adapter** 的维度数） |

两份的**语义不同**：留侧是「桩集合上的 List/Get/过滤语义」，迁侧是「真实内置集合上的产品事实」。这不是重复代码，是两层职责（与 P1a 把 `adapterwiring` 与 `internal/adapter` 分开同构）。
原函数名 `newBuiltinAdapterService` **留给迁侧**；留侧改名 `newStubAdapterService`，避免同名不同义。

### 4.3 `doProgramJSON` / `cpTestDB` / `programDefFromRecord` 等

| Helper | 处理 |
|---|---|
| `doProgramJSON`（`program_handler_test.go:29`） | 留侧保留；**迁侧拷一份**（10 行 gin helper，跨包不可见）。 |
| `cpTestDB`（`testmain_test.go:179`，依赖 `TestMain` 装配的包级 `testDB`） | **不复制**。唯一需要 DB 的 `plugin_registry_e2e_test.go` 判为留侧（§3.9）⇒ `tests/controlplanewiring` 全程无 DB 依赖，也就不需要复制 `TestMain` / `openControlPlaneTestDB` / `acquireTestDBLock`（DB 顾问锁若漏拷，两个包会并发打同一个测试库，是最难查的一类抖动）。 |
| `newProgramTestEnv`（`program_handler_test.go:19`） | 只在留侧；迁侧若需要，写自己的 `newWiringEnv(t)`（6 行）。 |
| `timeZeroForTest` / `containsProjectMarker` / `diffContextConfig` / `jsDemoProject` | 跟着宿主文件走（`timeZeroForTest` 随 `programs_test.go` 迁出；`jsDemoProject` 只在 `runner_serve_eval_test.go` 里定义与使用，留侧保留）。 |

### 4.4 新增的共享桩（`internal/controlplane/stub_adapter_test.go`）

**这是留侧所有改桩的唯一事实源**，只允许有一个：

```go
package controlplane

// 本文件是 internal/controlplane 包内测试的**中性桩集合**（P1b）。
//
// 为什么要它：Core 不得 import 具体 Adapter 或 Composition Root（positioning §10.1），
// 而包内测试过去靠 bootstrap.Builtins() 拿「一套能跑的实现」。桩把这件事中性化：
// ID 不再是任何真实产品，断言只涉及 Core 语义。
//
// 反例警戒：桩**不得**用来替换「被测对象本身就是某个真实 Adapter」的用例 ——
// 那会让断言变成空断言。这类用例已迁到 tests/controlplanewiring（见 p1b-design §3）。

type stubAdapter struct{ m *adapter.Manifest }   // 12 个方法：直接搬 adapter_service_test.go:131 的 externalStubAdapter

// stubAdapterRegistry 返回固定 4 个 Adapter：
//   - stub-lang-adapter      Language 类型，Language "go"，声明 3 个 LoadDimension
//   - stub-cpp-adapter       Language 类型，Language "cpp"，1 个维度
//   - stub-js-adapter        Language 类型，Language "javascript"，声明 ServeEndpoint=8080 + 实现 LoadDriver
//   - stub-domain-adapter    Domain 类型，Language "cpp"，声明 3 个 LoadDimension + 1 个 DomainOperation
func stubAdapterRegistry(t *testing.T) *adapter.Registry

// newStubRegistry = NewRegistryWithAdapters(t.TempDir(), t.TempDir(), stubAdapterRegistry(t), stubProgramDecls()...)
func newStubRegistry(t *testing.T) *Registry

// stubProgramDecls 提供一条领域程序声明（ID "stub-domain-program"），
// 使 DomainCapabilities / loadDimensionsOf 的路径在包内仍可测。
func stubProgramDecls() []adapter.ProgramDecl
```

**为什么 4 个、为什么必须有一个声明 `ServeEndpoint` 的**：`stub-lang-adapter`/`stub-cpp-adapter` 支撑语言归一匹配断言；`stub-domain-adapter` 支撑领域能力与维度断言；`stub-js-adapter` 支撑 `runner_serve_eval_test.go` 的 serve 判定（否则用例静默退化仍绿，见 §6.6(b)）。

### 4.5 迁完后 `internal/controlplane` 包内测试还能编译吗？—— 能，判据如下

```bash
# ① 只编译不运行（最快，能抓「helper 被带走」这类错误）
CGO_ENABLED=0 $GO vet ./internal/controlplane
# 期望 exit 0（vet 会编译 _test.go）

# ② 显式编译测试二进制（比 vet 更直白）
CGO_ENABLED=0 $GO test -c -o /dev/null ./internal/controlplane
# 期望 exit 0

# ③ 跑一遍（改动前基线 = ok 26.7s）
CGO_ENABLED=0 $GO test ./internal/controlplane -count=1
# 期望 ok，且 PASS 数不少于改动前

# ④ 迁出包自己也必须编译 + 全绿
CGO_ENABLED=0 $GO vet ./tests/controlplanewiring
CGO_ENABLED=0 $GO test ./tests/controlplanewiring -count=1

# ⑤ 反向证明「包边界没被绕过」：留侧不得再出现 bootstrap / 产品包
grep -rn 'internal/adapter/\(bootstrap\|starrocks\|pulsar\|goadapter\|jsadapter\)' internal/controlplane/*.go
# 期望：无输出（exit 1）
```

---

## 5. 跨批联动检查

### 5.1 本批改动会连带改哪些「不在违规清单」的文件（必改，否则静默回归）

| 文件 | 为什么必须改 | 属本批？ |
|---|---|---|
| `internal/controlplane/program_handler.go` | `SyncPrograms` 两次 `builtinPrograms()`（L668/L688）→ `reg.builtinDefs()`；不改则注入程序不落库、BuildSpec 不回填 | ✅ **本批**（§2.2） |
| `internal/controlplane/runner.go` | L249 `programMeta(...)` → `r.reg.ProgramType/SourceType`；不改则 starrocks/pulsar 任务的 program_type 变空 | ✅ **本批**（§2.2） |
| `internal/controlplane/persist.go` | L376-378 `SaveBuildSpec` 签名 + `programMeta` 删除 | ✅ **本批**（§2.2） |
| `cmd/rsi-web/main.go` | L330 传入 `bootstrap.Programs()...`；L978 `SaveBuildSpec` 新签名 | ✅ **本批**（§2.1/§2.2） |
| `internal/adapter/adapter_handler_test.go` | 用了 `newBuiltinAdapterService` | ✅ **本批**（§3.7） |
| `docs/governance/core-hygiene-baseline.json` | shrink-only 再生成 | ✅ **本批**（§6.5） |

### 5.2 对 P1c / P1e / P1f 的影响：**无**

| 批次 | 是否被本批波及 | 依据 |
|---|---|---|
| **P1c** `internal/optimizer`（22 处 / 4 边） | **否** | 本批不动 `optimizer` 任何文件；`Goal`/`SearchStrategy` 的类型与语义不变。`space.go` / `engine.go` 的注释去产品化与本批无交集。**但**：`runner.go:249` 的 `ProgramType/SourceType` 取值口径变了（用户程序从空值变成真值）⇒ 若 `optimizer` 侧有对空 program_type 的隐式兜底，P1c 开工时用 `grep -rn "program_type\|ProgramType" internal/optimizer` 复核一次（预期 0 命中，因为 `EnsureBaseResources` 只写 DB）。 |
| **P1e** `internal/{model,agent}`（8 处 / 2 边） | **否** | 不 import `controlplane`；`model.Program` 的 program_type 是 DB 列，取值变化只在「用户程序首次落库」时体现（§两处的 `programMeta` 修正），不影响 `model` 的代码。 |
| **P1f** `internal/{global,knowledge,worker,meta}`（90 处 / 2 边） | **否（有 1 条已知耦合）** | `internal/worker/executor.go:4` 的注释说「resolve 由 `bootstrap.Builtins().Get` 注入」——那是 **P1f 自己的** bootstrap 边（`internal/worker → bootstrap`），本批不清它。本批只清 `from=internal/controlplane` 的 11 条。 |

### 5.3 对 P1a 已交付物的影响：**1 处必须知情的语义变化**

P1a §5.7.2(a) 把 `component_test.go` **零改动**当作「`supportsDomainOp` 行为等价」的 canary。本批 §3.5 把这个文件拆开（产品用例迁出）。⇒ **P1a 的 canary 在 P1b 之后不再原地存在**，替代物是：
- 迁出侧：`tests/controlplanewiring/component_test.go` 用 `DomainCapabilities` 断言同一组 6/8 项与跨产品负例；
- 留侧：`TestSupportsDomainOpRejectsUndeclaredOp`（中性桩）钉住「实现了接口 ≠ 支持所有 op」。

⇒ **P1b 的 PR 描述必须写这一句**，否则将来有人拿 P1a 的 canary 命令复核会以为它被删了。另外 P1a §2.4 的 `Manifest.DeclaresDomainOperation` 与本批无交集（本批不动 `adapter/component.go`、不动 `manifest.go`）。

### 5.4 对本批内其他「看着像但不动」的文件

| 文件 | 不动理由 |
|---|---|
| `internal/controlplane/dto.go` | `Program` DTO 字段零变化（§2.1 结论） |
| `internal/controlplane/component.go` | P1a 已清零，本批只**读**它 |
| `internal/controlplane/program_handler.go` 的 `buildDef` | 用户注册路径与内置声明是两条路（`buildDef` 会做 `AdapterManifest` 校验并拒绝未注册 Adapter；内置声明由 Composition Root 的漂移守卫负责），**不合并** |
| `tests/adapterwiring/*` | P1a 的迁移层，本批不动 |
| `internal/replay` | 不在守卫范围（P1a Q4 已登记为已知盲区），本批无编译连带 |

---

## 6. 验收判据（可机械执行）

前置：
```bash
cd /Users/zmb/study/RSIPlateform
GO=/Users/zmb/rsi-toolchain/go/bin/go
export CGO_ENABLED=0
```

### 6.1 本目录违规 = 0

```bash
$GO run ./internal/governance/corehygiene/cmd/corehygiene --by-file 2>/dev/null \
 | awk -F'\t' 'NR>1 && $2 ~ /^internal\/controlplane\// {s += $3+$4+$5} END {print "P1b违规=" s+0}'
```
**期望**：`P1b违规=0`（全部清零后这些路径不再出现在 TSV 里，`s+0` 保证 0 行时输出 `0`）

### 6.2 依赖边：`from` 属 controlplane 的边 = 0

```bash
# ① 直接证据（比看总数更硬：把「11 条边」落到「零 import」）
grep -rn 'rsi-platform/internal/adapter/' internal/controlplane/*.go \
 | grep -v 'rsi-platform/internal/adapter"' | grep -v 'adapter/sourceutil'
echo "exit=$?"
# 期望：无输出，exit=1
# 说明：internal/adapter（顶层包）与 internal/adapter/sourceutil 是允许的；
#       其余任何 internal/adapter/<子包> 都不允许。

# ② 守卫口径（若基线还没再生成，这里会先报 FAIL，做完 6.5 再跑）
python3 - <<'PY'
import json
d=json.load(open('docs/governance/core-hygiene-baseline.json'))
print("controlplane 边 =", sum(1 for e in d['dependency_edges'] if e['from']=='internal/controlplane'))
PY
# 期望：controlplane 边 = 0
```

### 6.3 守卫总数字（自己验算）

```bash
$GO run ./internal/governance/corehygiene/cmd/corehygiene | grep 'status='
```
**期望（逐字）**：
```
status=PASS  基线违规=120  当前违规=120  基线依赖边=9  当前依赖边=9
```
**验算**（三项独立可核）：
- `265 − 145 = 120` ✓（§0.1 实测 controlplane 145）
- `20 − 11 = 9` ✓（§0.1 实测 11 条 `from=internal/controlplane`）
- 分量自洽：`120 = controlplane 0 + global 59 + knowledge/domain 25 + optimizer 22 + agent 6 + worker 6 + model 2 = 120` ✓（这些目录本批不动，数字必须**逐一不变**）
- **若出现 `internal/controlplane` 之外的目录数字下降 ⇒ 越界**（改了不属于本批的文件）

### 6.4 构建 / vet / gofmt

```bash
$GO build ./...                       # 期望 exit 0
$GO vet ./...                         # 期望 exit 0

# gofmt 只判本批改动与新增文件（仓库有 104 个既有未格式化文件，全仓判据不可用）
gofmt -l \
  internal/controlplane/programs.go internal/controlplane/program_handler.go \
  internal/controlplane/meta.go internal/controlplane/resolve.go \
  internal/controlplane/environment_fingerprint.go internal/controlplane/runner.go \
  internal/controlplane/persist.go \
  internal/controlplane/stub_adapter_test.go \
  internal/controlplane/component_test.go internal/controlplane/load_matrix_handler_test.go \
  internal/controlplane/meta_test.go internal/controlplane/dto_qualification_test.go \
  internal/controlplane/n14_rollback_context_test.go internal/controlplane/program_handler_test.go \
  internal/controlplane/runner_serve_eval_test.go internal/controlplane/runner_serve_gc_test.go \
  internal/controlplane/adapter_service_test.go internal/controlplane/adapter_handler_test.go \
  internal/controlplane/plugin_registry_e2e_test.go \
  internal/adapter/program_decl.go internal/adapter/starrocks/programs.go \
  internal/adapter/pulsar/programs.go internal/adapter/bootstrap/programs.go \
  internal/adapter/bootstrap/programs_test.go \
  cmd/rsi-web/main.go \
  tests/controlplanewiring/*.go
# 期望：空输出
```

> `environment_fingerprint.go` 改动前就不干净（§0.1）⇒ 改完必须 `gofmt -w`，否则本条不过。

### 6.5 对外契约：`/api/v1/programs` 逐字不变（本批唯一有对外风险的判据）

改**之前**先存快照，改**之后**比对：

```bash
# 改动前（在 feat/p1b-controlplane 的起点 commit 上跑）
cat > /tmp/dump_programs_test.go <<'EOF'
package controlplane

import (
	"encoding/json"
	"os"
	"testing"

	"rsi-platform/internal/adapter/bootstrap"
)

func TestZZDumpPrograms(t *testing.T) {
	r := NewRegistryWithAdapters("/w", "/w/demo", bootstrap.Builtins(), bootstrap.Programs()...)
	b, _ := json.Marshal(r.Programs())
	os.WriteFile(os.Getenv("RSI_DUMP_OUT"), b, 0o644)
}
EOF
cp /tmp/dump_programs_test.go internal/controlplane/zz_dump_programs_test.go   # 改动前的版本去掉 Programs()... 参数
RSI_DUMP_OUT=/tmp/programs_before.json $GO test ./internal/controlplane -run TestZZDumpPrograms -count=1
# 改动后同样跑一次 → /tmp/programs_after.json
diff <(python3 -m json.tool /tmp/programs_before.json) <(python3 -m json.tool /tmp/programs_after.json)
# 期望：无差异（尤其 name / adapter / adapter_id / domain_adapter / minimize / program_type / source_type）
rm internal/controlplane/zz_dump_programs_test.go
```

> 用一个**临时** dump 测试而不是 `curl`：程序列表依赖 `NewRegistryWithAdapters` 的构造，起完整服务成本过高；且 `Programs()` 正是生产路由的数据源（`cmd/rsi-web/main.go:876-878`：`api.GET("/programs", … c.JSON(200, gin.H{"programs": reg.Programs()}))`，已实测确认）。
> ⚠️ 若 `Program.Order`（内置在前、用户在后）因注入顺序变化而变 ⇒ 本判据会红。注入的顺序是「core demos 在前 9 条，注入的 2 条在后」，与今天 `builtinPrograms()` 里 starrocks/pulsar 排在**末尾**一致 ✓（`programs.go:263-264` 确实是最后两条）。

### 6.6 Tier A：确定性测试（必须全绿）

> **必须带 `-skip`**：P1a §5.7.0 已实测本仓库**没有**「跑一次全绿」的命令 —— `./internal/...` 全量会撞上 `-p 1` 才暴露的 6 条抖动源（`TestDockerExecutorRealTimeout` 同一条连跑两次一 PASS 一 FAIL；starrocks 5 条 compaction 走真实集群）。本批覆盖的 4 个包逐一如下：

```bash
$GO test ./internal/controlplane -count=1
$GO test ./internal/replay     -count=1
$GO test ./internal/adapter    -count=1 -skip 'TestDockerExecutorRealTimeout'
$GO test ./internal/adapter/starrocks -count=1 \
  -skip 'TestBenchmarkCompactionMode|TestValidateCorrectnessCompactionMode|TestBenchmarkEngineCompactionMode|TestBenchmarkStaticModeUnaffectedByCompactionKeys|TestStarRocksValidateCorrectness'
$GO test ./internal/adapter/bootstrap ./internal/adapter/pulsar ./internal/governance/corehygiene -count=1
$GO test ./tests/controlplanewiring -count=1      # 新增的迁移包，必须直接全绿（不走差分）
$GO test ./tests -count=1 -run TestNoProductNamesInCoreHygiene
```
**期望**：全部 `ok`。
**对照基线**：`internal/controlplane` 改动前实测 `ok 26.736s`（§0.1）；改动后必须 `ok`，且 **PASS 条数不得减少**（新增用例多于迁出用例，所以应当增加）。

> 门禁测试名是 **`TestNoProductNamesInCoreHygiene`**（`tests/core_hygiene_test.go:26`）。CLI 提示里的 `-run TestNoProductNamesInCore` 是过期文案，跑它会匹配 0 条并静默通过（假通过）。

### 6.7 防「桩让断言变空」的专项判据（本批特有）

改桩最容易出的错是：桩不满足原用例的前提，用例退化成一条空断言**但仍然通过**。三条硬判据：

**(a) 语言归一匹配仍被钉住**（`adapter_service_test.go` 改桩后）
```bash
$GO test ./internal/controlplane -count=1 -run TestAdapterServiceListFilters -v
# 期望 PASS，且桩集合必须满足：language=cpp 命中 2 个（1 语言 + 1 领域）
```

**(b) serve 判定没有被桩降级**（`runner_serve_eval_test.go` 改桩后）
```bash
$GO test ./internal/controlplane -count=1 \
  -run 'TestExecuteInjectsServeRunnerOnFallbackPath|TestExecuteInjectsServeRunnerOnLLMPath|TestExecuteOnceModeEmitsReason' -v
# 期望 PASS。
# 反向验证（必做一次）：临时把桩里的 ServeEndpoint 去掉 → TestExecuteInjectsServeRunner* 必须变红。
# 变不红 ⇒ 桩没被真正使用，用例已退化为空断言，先修桩再继续。
```

**(c) 迁移用例仍在验真实 Adapter**（`tests/controlplanewiring`）
```bash
grep -c 'internal/adapter/bootstrap' tests/controlplanewiring/*.go
# 期望：每个含 Registry 构造的文件都 import bootstrap（说明用的是真实内置集合，不是桩）

grep -rn '"starrocks"\|"pulsar"\|starrocks-adapter\|pulsar-adapter' tests/controlplanewiring/*.go | wc -l
# 期望：> 0（P1-pre §5.2「保留真实 Adapter」的机械证据；本包允许出现产品名）
```

### 6.8 基线（shrink-only + 同 commit）

```bash
RSI_COREHYGIENE_UPDATE=1 $GO test ./internal/governance/corehygiene -run TestRegenerateBaselineShrinkOnly -v
grep -c '"path"' docs/governance/core-hygiene-baseline.json   # 期望 120（原 265）
grep -c '"from"' docs/governance/core-hygiene-baseline.json   # 期望 9（原 20）
git status --porcelain docs/governance/core-hygiene-baseline.json   # 期望空（已随 commit 落地）
```
口径指纹必须仍是 `9917e827358cac4f`（本批不动 `checkedPackages`/`checkedFlatDirs`）⇒ 不会报 `ErrDirDigestMismatch`。
`added` 非空时该命令会直接 `Fatalf` 拒写 —— 所以**它同时是「没有新增违规」的判据**。

---

## 7. 风险与遗留

### R1（高）：桩改得不对会让 3 类用例「变绿但失效」

`adapter_service_test.go` 的过滤断言、`runner_serve_*` 的 serve 判定、`component_test.go` 的 dispatch 负例，都是「先有前提、才有断言」的形态。桩不满足前提时，用例照样 PASS。
**缓解**：§6.7 的三条专项判据（其中 (b) 要求做一次「故意破坏桩 ⇒ 必须变红」的反向验证）。**这三条不许省**。

### R2（中）：`programMeta` 删除会让用户程序的 program_type/source_type 从空值变成真值

`EnsureBaseResources` / `ensureProgram` 会把这些值写进 DB。对**已存在的用户程序**，下次保存时会从 `""` 更新为真实值。
判定：这是**修正**（原实现只认内置程序，用户程序永远是空），不是回归。但它会改 DB 既有行 ⇒ 若某处按空值做过判断（预期不存在），会显现。
**缓解**：`grep -rn 'program_type' internal/ --include='*.go' | grep -v _test` 复核一遍；确认没有「空 program_type 才走某分支」的逻辑（已抽查 `persist.go:44-60` 的 `EnsureBaseResources` 只是写库，不分支）。

### R3（中）：`Programs()` 与 `Instances()` 的漂移

新增一个 domain Adapter 忘了在 `bootstrap.Programs()` 加声明 ⇒ 前端程序列表缺一条，但 Adapter 列表正常、能力清单正常，**看起来都接好了**（AGENTS.md 的典型反例形态：`Facts.InsufficientWindows`）。
**缓解**：`internal/adapter/bootstrap/programs_test.go` 的 `TestEveryDomainAdapterDeclaresProgram`（§2.1）把它变成编译期/测试期失败。这是本批新增的**唯一**守卫能力，必须有。

### R4（低）：`tests/controlplanewiring` 与 `tests/adapterwiring` 的边界可能糊

`adapterwiring` 是「adapter 侧接线」，`controlplanewiring` 是「controlplane 侧接线」。`dependency_observer_e2e_test.go` 这种「用真实 Adapter 验 controlplane 门禁」的用例天然跨界。
**裁定**：按**被测对象所属的 Core 包**归，不按「用了谁的 Adapter」归 ⇒ `dependency_observer_e2e_test.go` 归 `controlplanewiring`（被测的是 `controlplane.GateDependencies`）。包内 `doc.go` 必须写这句判据，否则下一批（P1c/P1e）会再讨论一次。

### R5（低）：迁移后 `./internal/controlplane` 单跑不再覆盖产品接线

与 P1a §4.4 同型：不变量已由**结构**接管（有人往 `internal/controlplane` 重新 import 产品包 ⇒ 边 0→1 ⇒ `corehygiene` 报 `added` ⇒ 门禁变红），不靠人记。

### R6（登记，不在本批做）

| 事项 | 归属 |
|---|---|
| `internal/worker` 的 `bootstrap` 边（P1f） | P1f |
| `internal/replay` 未纳入守卫（P1a Q4 已登记为盲区） | 口径变更，未排期 |
| `capabilityLabel`（`programs.go:67-87`）里的 `Compaction`/`Broker` 等领域词 | 不在词表（`productTokens = {starrocks, pulsar}`），守卫抓不到；改它要动用户可见标签 ⇒ 属改语义，未排期（同 P1a R2） |
| `builtinPrograms()` 里 9 条语言 demo 的 `Name` 是中文展示名 | 无产品 token，本批**不动** |

---

## 8. 施工顺序（一个 commit，中间态不编译就白改）

| 步 | 动作 | 文件 |
|---|---|---|
| 1 | 中性声明类型 + 产品声明 + bootstrap 汇总 + 漂移守卫 | `internal/adapter/program_decl.go`、`starrocks/programs.go`、`pulsar/programs.go`、`bootstrap/programs.go`、`bootstrap/programs_test.go` |
| 2 | Core 组装与取数口（同一 commit 内） | `programs.go`（构造器变参 + `programDefsFromDecls` + `builtinDefs` + 删两条 + 删 `programMeta` + L31/L376）、`program_handler.go`（SyncPrograms ×2）、`runner.go:249`、`persist.go`（`SaveBuildSpec` 签名）、`cmd/rsi-web/main.go:330,978` |
| 3 | 生产注释中性化 + gofmt | `meta.go:219`、`resolve.go:58`、`environment_fingerprint.go:183`（`gofmt -w`） |
| 4 | 包内桩 + 留侧改桩 | `stub_adapter_test.go`（新）、`adapter_service_test.go`、`adapter_handler_test.go`、`program_handler_test.go`、`plugin_registry_e2e_test.go`、`runner_serve_gc_test.go`、`runner_serve_eval_test.go`(留的 6 个)、`meta_test.go`、`dto_qualification_test.go`、`n14_rollback_context_test.go`、`load_matrix_handler_test.go`(留的半边)、`component_test.go`(留的半边) |
| 5 | 迁移落地 | `tests/controlplanewiring/`：`doc.go`（包级说明 + 归属判据，见 R4）、`resolve_test.go`、`discovery_report_test.go`、`component_test.go`、`programs_test.go`、`load_matrix_handler_test.go`、`load_dimensions_exposure_test.go`、`dependency_observer_e2e_test.go`、`builtin_program_config_validation_test.go`、`worker_capability_coverage_test.go`、`e2e_real_program_test.go`、`real_serve_eval_test.go`、`helpers_test.go`（本地 `doProgramJSON`/`newWiringEnv`） |
| 6 | 基线再生成（shrink-only） | `docs/governance/core-hygiene-baseline.json` |

> 步 1/2 必须在**同一个 commit**：只做步 1 时 `adapter.ProgramDecl` 无消费者（违反 AGENTS.md），只做步 2 时构造器引用不存在的类型 ⇒ 编译不过。步 5 与步 4 同理（`newRegistryWithBuiltins` 的消费点被拆到两侧）。

---

## 9. 本批不做的事（防范围蔓延）

| 不做 | 归属 |
|---|---|
| `internal/global` / `knowledge/domain` / `optimizer` / `agent` / `worker` / `model`（120 处） | P1c–P1f |
| 把 `internal/replay` 纳入守卫 | 口径变更（P1a Q4） |
| 扩词表（`Broker`/`Compaction`/`BE`/`FE`） | 未排期（同 P1a R2） |
| `capabilityLabel` 的中文标签中性化 | 改语义（用户可见），未排期 |
| 合并 `buildDef`（用户注册路径）与 `ProgramDecl`（出厂声明） | 两条路径的校验责任方不同（§5.4），合并会削弱其中一侧 |
| `tests/adapterwiring` 的任何改动 | P1a 已结项 |
