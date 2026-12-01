# PRD：C++/Java 源码 AST 精确解析（程序模型补强）

## 1. 项目信息

| 项 | 内容 |
|---|---|
| Language | 中文 |
| Project Name | `cpp-java-ast` |
| 编程语言/栈 | Go 1.22（后端，`internal/adapter/sourceutil`），React + Antd 前端 |
| 当前分支 | `feature/cpp-java-ast` |
| 原始需求复述 | 把 RSI 平台 `ParseModel` 对 C++/Java 的程序模型解析，从「正则凑合」升级为「精确 AST 解析」，使函数定义、行号、调用关系、依赖、类/命名空间结构都能被准确提取，根治复杂源码（模板、重载、命名空间、成员函数、注解、泛型、内部类）的解析错误。 |

---

## 2. 产品定义

### 2.1 产品目标（一句话）

用「纯 Go 的 tree-sitter AST 解析」替换/增强 `sourceutil` 中对 C++/Java 的正则解析路径，产出结构化、行号精确、调用关系可信、含类/命名空间语义的统一 ProgramModel，作为「精准上下文供给（SliceContext）」与「函数知识模型」的可靠地基。

### 2.2 可衡量目标（Goal，带基线）

- **G1 函数/方法识别精度**：在含模板、函数重载、命名空间、成员函数、`operator<<`、注解、泛型、内部类、默认参数、lambda 的 C++/Java 回归语料集上，函数/方法定义识别的 **F1（精确率+召回率）≥ 99%**，且不把控制流关键字（`if/for/while/switch`）与函数声明/调用误判为定义。（现状：正则实现用 `seen[name]` 对重载去重，C++/Java 重载会**直接丢失**；模板/成员函数/注解场景会漏报或误报。）
- **G2 行号精确性**：对语料集内每个函数/方法，`LineStart`/`LineEnd` 与真实源码行号 **100% 一致**（1-based，含多行签名、`template`/注解独占一行的情况），使 `SliceContext` 切片不越界、不丢签名。（现状：`locateBraceFuncs` 回溯到行首，多行签名/上一行修饰符会错位。）
- **G3 调用关系（call graph）**：函数体内对「本程序内函数/方法」的直接调用关系 **召回率 ≥ 99%**，能区分 `obj.method()`、`this.method()`、`ns::func()`、重载与 `operator<<` 等，且不把成员访问/类型名/模板参数误报为调用。（现状：`extractCalls` 用 `\b(ident)\s*\(` 全量匹配后按函数名集合过滤，跨同名/成员方法/运算符会误判。）
- **G4 依赖提取**：C++ `#include`（含前置空白、条件编译块内）与 Java `import`（含 `static import`、通配 `.*`）**召回率 100%**，去重且保持声明顺序。

### 2.3 用户故事

1. **作为平台开发者**，我希望接入一个含函数重载与模板的 C++ 程序时，程序详情页能列出**每一个**重载函数及其正确行号，这样我才能把 pprof 热点精确映射到源码位置，而不是看到「同名函数被合并成一个」。
2. **作为优化 Agent**，我希望 `SliceContext` 在 Java 程序里能只切出「热点方法 + 其直接调用的方法」，并且不会因为注解/内部类/泛型导致方法体边界算错，这样我给 LLM 的上下文才足够精炼且完整。
3. **作为平台用户**，我希望在发现报告里看到 C++ 的命名空间/类归属、Java 的类归属（`ClassA::foo` / `ClassA.foo`），这样我能理解函数之间的结构关系，而不是一屏无上下文的函数名列表。
4. **作为 Adapter 维护者**，我希望 AST 解析在纯 Go 后端、`CGO_ENABLED=0` 的构建约束下**零外部二进制依赖**可编译运行，这样 Worker 镜像不必额外安装 clang/JVM/C 编译器。

---

## 3. 技术选型结论（本 PRD 核心）

### 3.1 结论先行

**推荐：引入「纯 Go 的 tree-sitter 运行时」作为 C++/Java 的 AST 解析引擎，并在 sourceutil 内新增 `Parser` 抽象层；保留现有正则实现作为「AST 不可用/解析失败」时的降级兜底。**

关键澄清（修正任务假设）：**主流 tree-sitter Go 绑定（`github.com/smacker/go-tree-sitter`、`github.com/tree-sitter/go-tree-sitter`）底层通过 cgo 编译并链接 tree-sitter 的 C 运行时与 C grammar，并非「纯 Go 零 cgo」**——它们与项目的 `CGO_ENABLED=0` 构建约束直接冲突，不能直接采用。

满足 `CGO_ENABLED=0` 的 tree-sitter 路线是以下两者之一（详见 3.2）：

- **A. 纯 Go 重写运行时**：`github.com/odvcencio/gotreesitter`（Pure-Go，无 CGo、无 C 工具链，直接加载 tree-sitter 的 parse-table 格式，内置 206 种 grammar，含 C++/Java）。**推荐首选**，但需在实现前做一次技术验证（成熟度、Go 1.22 兼容性、C++/Java external scanner 覆盖度）。
- **B. WASM 运行时封装**：`github.com/malivvan/tree-sitter`（wazero + tree-sitter WASM build）。同为 cgo-free，但明确要求 **Go 1.23.4+**，与本项目 `go 1.22` 不兼容，列为备选。

### 3.2 方案权衡表

| 方案 | 精度 | 依赖 | 与 CGO_ENABLED=0 兼容 | 工作量 | 结论 |
|---|---|---|---|---|---|
| **tree-sitter（纯 Go 运行时 A）** | 高（真 AST，容错解析） | 仅 Go module | ✅ 兼容 | 中（引入+封装+query 编写） | ✅ **首选** |
| tree-sitter（WASM/wazero B） | 高 | 仅 Go module（wazero） | ✅ 兼容，但需 Go 1.23+ | 中 | ⚠️ 备选（受 go 1.22 约束阻断） |
| tree-sitter（smacker/tree-sitter 官方 cgo 绑定） | 高 | **需 CGO + C 编译器** | ❌ 不兼容（`CGO_ENABLED=0`） | 中 | ❌ 不可行 |
| libclang（cgo 绑定） | 高（含类型/语义） | **需 cgo + 系统 clang** | ❌ 不兼容 | 高 | ❌ 不可行 |
| javaparser（Java 生态） | 高（仅 Java） | **需 JVM** | 架构引入 JVM，且不解决 C++ | 高 | ❌ 不可行 |
| 自写递归下降解析器 | 可控 | 无 | ✅ 兼容 | 高（模板/宏/注解极易错） | ⚠️ 仅作兜底增强 |
| 现状正则（demo 级） | 低（重载去重/模板误报） | 无 | ✅ 兼容 | 0 | ❌ 作为兜底保留，不再作为主路径 |

### 3.3 落地形态（建议）

在 `internal/adapter/sourceutil` 新增一个**语言无关的 AST 解析接口**，把「用什么解析器」与「怎么产出 ProgramModel」解耦：

```go
// Parser 产出结构化符号，屏蔽 tree-sitter/正则的实现差异。
type SymbolParser interface {
    // Parse 返回函数/方法定义、调用关系、类/命名空间归属、依赖。
    Parse(src string) (*SymbolTable, error)
}

// SymbolTable 是 AST 产出的中间结构，再映射回现有 ProgramModel（扩展版）。
type SymbolTable struct {
    Functions    []FunctionSym   // 含 QualifiedName / OwnerClass / Namespace
    Calls        map[string][]string
    Dependencies []Dependency
    Classes      []ClassSym      // 新增：类/命名空间/结构体结构
}
```

- `cppadapter` / `javaadapter` 的 `ParseSource` 改为：优先用 AST `SymbolParser`，失败时降级到现有正则 `parseFunctions`（保留现有 `CppLang`/`JavaLang`）。
- **不破坏现有公共 API**：`ParseModel(src, lang, programID, file)` 签名保持兼容（内部按语言路由到 AST），`ListFunctions`/`ReplaceFunction` 继续可用（`ReplaceFunction` 的 AST 化见 P1）。

---

## 4. 需求池（P0/P1/P2 分级，带验收标准）

### P0（必须做，本次补强的核心）

**P0-1 引入纯 Go tree-sitter 运行时并完成 C++/Java grammar 接入**
- 描述：引入方案 A（gotreesitter，或验证后的等价纯 Go 运行时），接入 `tree-sitter-cpp` 与 `tree-sitter-java` grammar，封装 `SymbolParser` 接口。
- 验收：`make build`（`CGO_ENABLED=0`）与 `make test` 通过；无任何 cgo/C 编译器/JVM 依赖；解析一个含模板+重载的 C++ 文件与一个含注解+泛型+内部类的 Java 文件能产出 AST 节点。

**P0-2 精确函数/方法识别（替换 `locateBraceFuncs` + `parseFunctions` 的 C++/Java 分支）**
- 描述：基于 AST 提取函数/方法定义，支持：函数重载、模板函数、命名空间内函数、类成员函数（`void A::f()`）、`operator<<`、Java 注解（`@Override`）、泛型方法、内部类方法、构造/析构、默认参数、lambda（不计入顶层函数但不得破坏外层函数体边界）。
- 验收：见 G1；**同名重载必须全部保留**（不再 `seen[name]` 去重）；控制流关键字零误报。对应现有缺陷点：`model.go:157-197` 的 `locateBraceFuncs` 中 `seen[name]` 去重逻辑。

**P0-3 精确行号（LineStart/LineEnd）**
- 描述：用 AST 节点的 start/end byte offset 计算 1-based 行号，正确处理「`template<typename T>` 独占一行 + 函数体下一行」「`@Override` 独占一行 + `public void f()`」「多行返回类型」等场景。
- 验收：见 G2；对 `SliceContext`（`context.go:34-48`）的切片结果逐用例断言包含完整签名首行。

**P0-4 精确调用关系（替换 `extractCalls`）**
- 描述：基于 AST 的 `call_expression` / `method_invocation` 节点提取调用，产出 `Calls`，能区分 `ns::func()`、`this.method()`、`obj.method()`、重载、`operator<<`，并映射回本程序函数名集合。
- 验收：见 G3；对 `main` 调用重载 `sum(int)` / `sum(long)` 的用例，能正确归属调用边（至少不丢失、不串函数）。

**P0-5 依赖提取增强（替换 `parseDependencies` 的 cpp/java 分支）**
- 描述：C++ 从 `preproc_include`（或预处理指令）提取 `#include`（含行首空白、`#ifdef`/`#if` 条件编译块内）；Java 从 `import_declaration` 提取（含 `static import`、通配 `import java.util.*`）。去重、保持声明顺序。
- 验收：见 G4；对 `#  include <vector>`（前置空白）与 `import static java.util.Objects.requireNonNull;`、`import java.util.*;` 全部正确提取。

**P0-6 ProgramModel 扩展：类/命名空间结构（新增 `Class`/`Namespace` 维度）**
- 描述：为 Function 增加 `QualifiedName` / `Owner`（类名/命名空间）字段，并新增类/结构体/命名空间列表，满足设计文档 `LanguageAdapterSDK §4.2`「保留 C++ 命名空间、Java Class 等语言语义」要求。
- 验收：`DiscoveryReport` 的函数表能展示 `A::foo` / `Main.sum` 归属；`ProgramModel` JSON 向后兼容（新增字段用 `omitempty`）。

### P1（应当做，紧随其后）

**P1-1 `ReplaceFunction` 的 AST 化（C++/Java）**
- 描述：函数级 Patch 目前用 `funcName + "("` + 括号匹配（`sourceutil.go:93-145`），对重载/模板/成员函数会替换错。改为基于 AST 定位到唯一函数节点后整体替换。
- 验收：对两个重载 `sum(int)`/`sum(long)`，指定替换 `sum(long)` 只替换目标重载，不误伤 `sum(int)`。

**P1-2 更多语言接入（Rust / Python）**
- 描述：Rust 当前无独立 adapter、Python 仍是缩进正则；在 AST 引擎就绪后，将 Rust 纳入（tree-sitter-rust），Python 评估 tree-sitter-python（缩进/装饰器场景）。**优先级低于 C++/Java**。

**P1-3 回归语料集与解析质量测试**
- 描述：在 `sourceutil` 建一个固定 fixture 目录（含模板/重载/命名空间/成员函数/注解/泛型/内部类/条件编译 include/static import 等），把 G1-G4 固化为表驱动单测（`go test` 自动跑）。
- 验收：`make test` 全绿；新增 fixture 时无需改测试框架。

**P1-4 解析失败降级与可观测**
- 描述：AST 解析遇到错误（语法错误文件/超时/grammar 不支持）时，记录结构化降级事件（language/file/reason），并回退正则兜底；`ParseSource` 返回结果中标注 `parse_engine=ast|regex`。
- 验收：对含语法错误的源码，不 panic、返回降级结果并带 `parse_engine=regex` 标记。

### P2（锦上添花）

**P2-1 增量解析缓存**：对同一文件（同 source hash）复用解析结果/解析树，避免重复全量解析；面向 Worker 多轮优化循环的性能优化。
**P2-2 宏展开与预处理器建模**：C++ 宏展开对函数/行号的影响做标记与降级说明（不追求完整预处理器，只标注受影响区间）。
**P2-3 结构体/类成员变量提取**：在 `ClassSym` 下补充字段/成员变量（供数据布局类优化参考）。
**P2-4 前端增强展示**：函数表增加「归属（类/命名空间）」列与解析引擎来源徽标；调用关系可视化（`calls` 边的简单图形）。

---

## 5. 现状代码映射（本次「替换/增强」的具体落点）

> 说明：以下均基于 `feature/cpp-java-ast` 分支实际代码盘点，避免泛泛而谈。

| 现有实现（文件:行） | 作用 | 本次动作 |
|---|---|---|
| `model.go:43-54` `ParseModel` | 统一程序模型入口 | 增强：内部按语言路由到 AST `SymbolParser`，失败降级正则 |
| `model.go:83-101` `parseFunctions` | 正则提取函数（mask→locate→extractCalls） | C++/Java 分支替换为 AST |
| `model.go:104-116` `locateFunctions` / `model.go:157-197` `locateBraceFuncs` | C++/Java 正则定位函数（含 `seen[name]` 去重） | **替换**为 AST 定位（根治重载去重、模板/成员函数误判） |
| `model.go:270-289` `extractCalls` | 正则提取调用关系 | **替换**为 AST `call_expression`/`method_invocation` |
| `model.go:294-332` `parseDependencies` | 正则提取 include/import | cpp/java 分支**增强**为 AST 预处理指令/import 节点 |
| `sourceutil.go:13-19` `Language` 结构 | 正则参数（FuncPattern/FuncKeyword/BraceDelimited） | 扩展：新增 parser 绑定字段，保持旧字段兼容 |
| `sourceutil.go:62-75` `ListFunctions` | 各 adapter 复用 | 内部路由到 AST（返回 `QualifiedName` 可选项） |
| `sourceutil.go:82-145` `ReplaceFunction` | 函数级 Patch | P1 改为 AST 定位（本轮可暂不，但需在 P1-1 覆盖） |
| `controlplane/programs.go:252-270` `Discover` | 消费 `ProgramModel` → `FunctionInfo`/dependencies | 透传新增归属字段到 DTO |
| `controlplane/dto.go:48-53` `FunctionInfo` | 前端 DTO | 增加 `qualified_name`/`owner`（`omitempty`，向后兼容） |
| `context.go:54-99` `SliceContext` | 精准上下文切片（依赖 LineStart/End + Calls） | 无需改逻辑，收益来自 G2/G3 的精度 |
| `cppadapter/cppadapter.go:73` / `javaadapter/javaadapter.go:74` | 调用 `ParseModel` + `ListFunctions` | 无需改调用点（内部路由已切换），仅验证 |
| `web/src/pages/projects/ProgramPage.tsx:44-103` | 函数表 + 依赖展示 | 可选增强（P2-4） |

---

## 6. UI 相关

- **本轮（P0）不改前端交互结构**：函数列表仍通过 `DiscoveryReport.functions`（`name / line_start / line_end / calls`）展示，AST 精确解析的收益直接体现在「列表更完整（重载不合并）、行号更准、调用关系更对」上，现有 `ProgramPage.tsx` 的表格无需改动即可呈现。
- **建议的轻量后端 DTO 扩展（不影响前端兼容）**：`FunctionInfo` 增加 `qualified_name` 与 `owner`（类/命名空间）字段（`omitempty`），便于后续展示归属；前端在 P2-4 再决定是否加列。
- **可选前端增强（P2-4）**：函数表新增「归属」列；依赖区区分 `#include` 与 `import` 来源；解析引擎来源徽标（`ast`/`regex`）。**均不阻塞 P0 交付**。

---

## 7. 待确认问题（Open Questions）

1. **纯 Go tree-sitter 运行时的选型与 Go 版本兼容**：`gotreesitter` 是否与 Go 1.22 兼容？其 C++/Java grammar 的 external scanner 覆盖是否足以通过 G1-G4 验收？若 C++（预处理器/模板）场景有缺口，是否接受「纯 Go 运行时 + 自写轻量递归下降兜底」的组合？（注：`malivvan/tree-sitter` WASM 方案需 Go 1.23+，与当前 `go 1.22` 冲突。）
2. **tree-sitter grammar 的引入方式**：采用「随模块内嵌编译好的 grammar blob」（纯 Go 运行时直接加载），还是「运行时按需加载」？binary 体积与首启延迟的取舍需确认。
3. **C++ 解析范围**：只解析 `.cpp`/`.cc` 单文件，还是需要跟随 `#include` 解析头文件以还原完整的类/模板定义？（当前 adapter 仅处理单文件 `examples/cpp-demo/main.cpp`，头文件解析会显著放大工作量。）
4. **正则是否保留为降级兜底**：确认保留（推荐）时，`parse_engine=ast|regex` 的标识是否需要贯穿到 `DiscoveryReport` 供用户可见？还是仅内部日志？
5. **性能预算**：单文件全量 AST 解析的预期延迟上限（例如 `<50ms`）？是否需要缓存/并发解析（P2-1），以支撑 StarRocks/Pulsar 级别大仓库的未来扩展？
