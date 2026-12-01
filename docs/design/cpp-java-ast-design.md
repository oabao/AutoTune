# C++/Java 源码 AST 精确解析 — 增量架构设计 + 任务分解

**文档版本：** V1.0
**分支：** `feature/cpp-java-ast`
**上游输入：** `docs/prd/cpp-java-ast-prd.md`（PRD）
**作者：** 架构师（高见远）
**状态：** 待评审

> 本文是「技术验证结论 + 增量实现方案 + 任务分解」三合一的架构设计文档。
> 关键结论先行：**`github.com/odvcencio/gotreesitter` 已验证可行**（纯 Go 零 CGo、Go 1.22 兼容、C++/Java grammar 完整可用、external scanner 覆盖模板/宏/注解/预处理器），作为 C++/Java 的 AST 主解析路径，保留正则兜底。

---

## 0. 技术验证结论（最关键一票：gotreesitter 可行性 ✅）

### 0.1 结论

**gotreesitter 通过验证，可作为 C++/Java 的 AST 解析引擎，满足 `CGO_ENABLED=0` 铁律。**

| 验证项 | 结论 | 证据 |
|---|---|---|
| Go 1.22 兼容 | ✅ | 其 `go.mod` 声明 `go 1.22.0`；本机 go1.22.5 编译运行成功 |
| 零 CGo | ✅ | `CGO_ENABLED=0 go build/run` 通过；`go list -f '{{if .CgoFiles}}...' -deps` 全依赖树输出 **NONE**（零 cgo 文件） |
| C++ grammar 完整 | ✅ | 模板 / 重载 / 命名空间 / 成员函数 / `operator<<` / `#include` / 条件编译 / 函数式宏 全部解析，`HasError=false` |
| Java grammar 完整 | ✅ | 注解 / 泛型 / 内部类 / `static import` / 通配 `import .*` 全部解析，`HasError=false` |
| 行号精确 | ✅ | AST 节点 `StartByte/EndByte` 精确到字节，可换算 1-based 行号 |
| Query API | ✅ | `NewQuery` + `Exec` 可用（函数/方法定义查询验证通过） |
| grammar 引入方式 | ✅ | **随模块内嵌压缩 blob**（`grammar_blobs`），`Language()` 首次调用反序列化；**无额外生成步骤、无运行时加载、无网络** |

### 0.2 验证代码（真实跑通，非伪代码）

```go
package main

import (
    "fmt"
    "github.com/odvcencio/gotreesitter"
    cpp "github.com/odvcencio/gotreesitter/grammars/cpp"
    java "github.com/odvcencio/gotreesitter/grammars/java"
)

func main() {
    // C++：模板 + 重载 + 命名空间 + 成员函数 + operator<<
    cppSrc := `
#include <vector>
namespace math {
template <typename T> T sum(T a, T b) { return a + b; }
}
class A {
public:
    int sum(int x) { return x + 1; }
    long sum(long x) { return x + 2; }
    friend std::ostream& operator<<(std::ostream& os, const A& a) { return os; }
};
int A::sum(int x, int y) { return x + y; }
int main() { math::sum<int>(1, 2); A a; a.sum(3); return 0; }
`
    t, _ := gotreesitter.NewParser(cpp.Language()).Parse([]byte(cppSrc))
    fmt.Println("CPP HasError:", t.RootNode().HasError()) // false

    // Java：注解 + 泛型 + 内部类 + static import + 通配 import
    javaSrc := `
import java.util.*;
import static java.util.Objects.requireNonNull;
public class Main {
    @Override public String toString() { return "Main"; }
    public <T> T identity(T v) { return v; }
    static class Inner { public int innerSum(int a, int b) { return a + b; } }
}
`
    jt, _ := gotreesitter.NewParser(java.Language()).Parse([]byte(javaSrc))
    fmt.Println("JAVA HasError:", jt.RootNode().HasError()) // false
}
```

构建命令：`CGO_ENABLED=0 go run .`（本机 go1.22.5 / arm64）。

### 0.3 验证关键观察（直接决定实现细节）

1. **C++ 模板函数的行号**：`function_definition` 节点起点在**返回类型**（如 `T`），不在 `template` 关键字；外层 `template_declaration` 才从 `template` 开始。→ **计算 `LineStart` 时须向上回看 `template_declaration`**（见 §2.3）。
2. **Java 注解行号**：`method_declaration` 节点起点**已包含**前置 `@Override` 注解（注解是 method 的 modifier 子节点）。→ `LineStart` 直接用 `method_declaration.StartByte()` 即可满足 G2（注解独占一行）。
3. **C++ 函数名形态**：`function_declarator` 内的名字子节点有三种：`identifier`（自由/模板/命名空间函数）、`field_identifier`（类内成员函数）、`qualified_identifier`（类外成员定义 `A::sum`，首段是 `namespace_identifier` 但语义是类名）、`operator_name`（`operator<<`）、`destructor_name`（析构）。→ 名字提取须按这几种形态分支（见 §2.3）。
4. **C++ 条件编译内的 include**：`#ifdef`/`#else` 内的 `preproc_include` 均能被树遍历找到（含行首空白 `  #include <x/feature.h>`），满足 G4「条件编译块内召回 100%」。
5. **C++ 调用形态**：`call_expression` 的 callee 可为 `identifier` / `field_expression`（`a.sum()`）/ `qualified_identifier`（`math::sum()`）/ `template_function`（`sum<int>()`）。→ 调用提取按 callee 形态取「可映射回本程序函数名」的标识符。
6. **grammar 引入零负担**：`grammars/cpp`、`grammars/java` 是独立子包，各只有 1 个 `.go` 文件，`Language()` 返回缓存 grammar；blob 内嵌，无需 `ts2go`/`tree-sitter-cli`/npm 等构建步骤。

### 0.4 二进制体积与首启延迟（Open Question 2 的实测答案）

- **体积**：引入 cpp+java grammar + 纯 Go 运行时后，二进制约 **+16MB**（`~1.3MB → ~17MB`；其中 grammar blob 本身仅约 0.5MB，大头是纯 Go 的 parser/lexer/query 运行时）。对服务端二进制可接受。
- **可选优化（P2）**：`-tags 'grammar_subset grammar_subset_cpp grammar_subset_java'` 可小幅缩小（实测 17M→15M）；`grammar_blobs_external` 可完全外置 blob 但引入运行时文件依赖，**不建议**。本期默认**不启用 build tags**，保持 Makefile 最小改动。
- **首启延迟**：grammar 首次反序列化在毫秒级以内，可忽略；通过 parser 复用（包级缓存）避免重复反序列化。

### 0.5 致命风险排查

- ❌ **未发现致命问题**：C++/Java grammar 均可用、无 cgo、无 Go 版本冲突。
- ⚠️ **需留意的非致命点**：gotreesitter 是较新的第三方库（v0.58.0），成熟度低于 smacker 官方绑定。已通过「解析失败降级正则」兜底该风险——即使未来升级/退化，也不会导致功能崩溃。

---

## 1. 增量实现方案

### 1.1 总体思路：`SymbolParser` 抽象层 + 内部路由 + 正则兜底

在 `internal/adapter/sourceutil` 内新增一个**语言无关的 AST 解析接口**，把「用什么解析器」与「怎么产出 ProgramModel」解耦：

```
ParseModel(src, lang, programID, file)
   │
   ├─ lang ∈ {cpp, java} ？
   │     ├─ 是 → parseModelAST：newSymbolParser(lang).Parse(src) → SymbolTable → ProgramModel(parse_engine=ast)
   │     │        失败/降级条件命中 → parseModelRegex（现有正则，parse_engine=regex）
   │     └─ 否 → parseModelRegex（go/python 现状，行为不变）
```

- **公共 API 不变**：`ParseModel(src, lang, programID, file)` 签名保持兼容，`cppadapter`/`javaadapter` **零改动**（内部路由已切换）。
- **正则保留为兜底**：`parseFunctions` / `parseDependencies` / `locateBraceFuncs` / `extractCalls` **一行不动**，继续服务 go/python 与 cpp/java 的降级路径。
- **不破坏架构铁律**：`controlplane` 不引入 gotreesitter 依赖；AST 引擎只存在于 `sourceutil` 内部，`controlplane` 只消费扩展后的 `ProgramModel`/`FunctionInfo`。

### 1.2 抽象层设计

```go
// SymbolParser 产出结构化符号，屏蔽 tree-sitter/正则的实现差异。
type SymbolParser interface {
    Parse(src string) (*SymbolTable, error)
}
```

- 两个实现：`CppSymbolParser`（tree-sitter-cpp）、`JavaSymbolParser`（tree-sitter-java）。
- 通过**包级注册表 + 工厂**解耦（见 §2.2），使「路由骨架」与「具体解析器」可分离交付。

### 1.3 ProgramModel 扩展（向后兼容）

| 结构 | 新增字段 | 说明 |
|---|---|---|
| `Function` | `QualifiedName` / `Owner` | 满足 §4.2「保留 C++ 命名空间、Java Class 语义」；`omitempty` 向后兼容 |
| `ProgramModel` | `Classes []Class` / `Namespaces []string` / `ParseEngine string` | 类/命名空间结构 + 解析引擎标识 |
| `Class`（新增） | `Name` / `QualifiedName` / `Kind` / `LineStart` / `LineEnd` | class/struct/interface/enum |

`QualifiedName` 示例：`math::sum`（C++ 命名空间）、`A::sum`（C++ 类）、`Main.sum`（Java 类）、`Main.Inner.innerSum`（Java 内部类）。`Owner` = 直接归属的类名/命名空间。

### 1.4 ReplaceFunction / ListFunctions 决策

| API | 本期（P0）动作 | 理由 |
|---|---|---|
| `ReplaceFunction` | **不改**，保留正则 | 其入参只有 `funcName`（无参数签名/无重载区分），AST 化需先扩展调用点传参（`adapter.ApplyPatch` 传签名或限定名），属 P1-1，避免本期范围膨胀 |
| `ListFunctions` | **不改**，保留正则去重 | 仅用于热点命名启发式与轻量枚举；精确函数列表由 `ParseModel` 的 `model.Modules[].Functions` 承载并流向 `DiscoveryReport`（见 §5 programs.go 映射） |

> P1-1 落地时：`FunctionSym` 已预留 `StartByte/EndByte`，未来 `ReplaceFunction` 可基于 AST 定位到唯一函数节点整体替换，根治重载误替换。

---

## 2. 文件列表（新增/修改，精确相对路径）

### 2.1 新增（均在 `internal/adapter/sourceutil/`）

| 文件 | 职责 |
|---|---|
| `internal/adapter/sourceutil/symbol.go` | `SymbolParser` 接口 + `SymbolTable`/`FunctionSym`/`ClassSym` + 工厂/注册表 |
| `internal/adapter/sourceutil/ast.go` | 公共 AST 工具：字节偏移→行号、命名节点遍历、调用名提取、依赖去重、树节点文本 |
| `internal/adapter/sourceutil/ast_cpp.go` | `CppSymbolParser`：C++ 函数/类/命名空间/依赖/调用提取 |
| `internal/adapter/sourceutil/ast_java.go` | `JavaSymbolParser`：Java 方法/构造/类/依赖/调用提取 |
| `internal/adapter/sourceutil/ast_cpp_test.go` | C++ AST 解析单测（模板/重载/命名空间/成员/operator<</条件 include） |
| `internal/adapter/sourceutil/ast_java_test.go` | Java AST 解析单测（注解/泛型/内部类/static+通配 import） |
| `internal/adapter/sourceutil/testdata/cpp/*.cpp` | C++ fixture 语料（G1-G4 回归） |
| `internal/adapter/sourceutil/testdata/java/*.java` | Java fixture 语料（G1-G4 回归） |

### 2.2 修改

| 文件 | 改动 |
|---|---|
| `internal/adapter/sourceutil/model.go` | `Function` +`QualifiedName/Owner`；`ProgramModel` +`Classes/Namespaces/ParseEngine`；新增 `Class`；`ParseModel` 拆为 `parseModelAST`（路由）+ `parseModelRegex`（现有逻辑下沉） |
| `internal/controlplane/dto.go` | `FunctionInfo` +`QualifiedName/Owner`；`DiscoveryReport` +`ParseEngine`（`omitempty`） |
| `internal/controlplane/programs.go` | `Discover` 透传 `QualifiedName/Owner` 到 `FunctionInfo`、`ParseEngine` 到 report |
| `go.mod` / `go.sum` | 新增 `github.com/odvcencio/gotreesitter v0.58.0`（及其传递依赖 `golang.org/x/sync`、`gopkg.in/yaml.v3`） |

> **不改**：`Makefile`（默认不启用 build tags）、`context.go`（SliceContext 逻辑不变，收益来自 G2/G3 精度）、`cppadapter`/`javaadapter`（内部路由已切换）、`web/*`（P0 不动前端）。

---

## 3. 数据结构与接口签名

### 3.1 类图（Mermaid）

```mermaid
classDiagram
    class SymbolParser {
        <<interface>>
        +Parse(src string) (*SymbolTable, error)
    }

    class SymbolTable {
        +Functions []FunctionSym
        +Classes []ClassSym
        +Namespaces []string
        +Dependencies []Dependency
    }

    class FunctionSym {
        +Name string
        +QualifiedName string
        +Owner string
        +LineStart int
        +LineEnd int
        +StartByte int
        +EndByte int
        +BodyStartByte int
        +BodyEndByte int
        +Calls []string
    }

    class ClassSym {
        +Name string
        +QualifiedName string
        +Kind string
        +LineStart int
        +LineEnd int
    }

    class CppSymbolParser {
        -lang *gotreesitter.Language
        +Parse(src string) (*SymbolTable, error)
    }

    class JavaSymbolParser {
        -lang *gotreesitter.Language
        +Parse(src string) (*SymbolTable, error)
    }

    class ProgramModel {
        +ProgramID string
        +Language string
        +ParseEngine string
        +Modules []Module
        +Classes []Class
        +Namespaces []string
        +Dependencies []Dependency
    }

    class Function {
        +Name string
        +QualifiedName string
        +Owner string
        +File string
        +LineStart int
        +LineEnd int
        +Calls []string
    }

    class Module {
        +Name string
        +Functions []Function
    }

    class Class {
        +Name string
        +QualifiedName string
        +Kind string
        +LineStart int
        +LineEnd int
    }

    class Dependency {
        +Name string
        +Version string
    }

    SymbolParser <|.. CppSymbolParser
    SymbolParser <|.. JavaSymbolParser
    SymbolParser --> SymbolTable : returns
    SymbolTable *-- FunctionSym
    SymbolTable *-- ClassSym
    SymbolTable *-- Dependency
    ProgramModel *-- Module
    ProgramModel *-- Class
    ProgramModel *-- Dependency
    Module *-- Function
```

### 3.2 接口与结构体签名（Go）

```go
// ---- symbol.go ----

// SymbolParser 语言无关的 AST 符号解析接口。
type SymbolParser interface {
    // Parse 从源码提取函数/方法、调用关系、类/命名空间归属与依赖。
    Parse(src string) (*SymbolTable, error)
}

// SymbolTable 是 AST 产出的中间结构，再映射回扩展版 ProgramModel。
type SymbolTable struct {
    Functions    []FunctionSym
    Classes      []ClassSym
    Namespaces   []string
    Dependencies []Dependency
}

// FunctionSym 函数/方法符号（含 AST 字节区间，供未来 ReplaceFunction 复用）。
type FunctionSym struct {
    Name          string   // 简单名（重载同名会重复出现，不去重）
    QualifiedName string   // 如 math::sum / A::sum / Main.sum
    Owner         string   // 直接归属类名/命名空间，如 A / math / Main
    LineStart     int      // 1-based，含 template/注解独占行
    LineEnd       int
    StartByte     int      // 定义节点起始（含 template_declaration/注解）
    EndByte       int      // 定义节点结束（函数体右括号之后，exclusive）
    BodyStartByte int      // 函数体 '{' 起始（调用提取范围下界）
    BodyEndByte   int      // 函数体 '}' 结束（调用提取范围上界，exclusive）
    Calls         []string // 函数体内直接调用的本程序函数名（按出现序去重）
}

// ClassSym 类/结构体/接口/枚举符号。
type ClassSym struct {
    Name          string
    QualifiedName string
    Kind          string // class / struct / interface / enum
    LineStart     int
    LineEnd       int
}

// 包级注册表（路由骨架与具体解析器解耦，支持并行交付）。
var symbolParsers = map[string]func() SymbolParser{} // 键：lang.Name（cpp/java）

// registerSymbolParser 由 ast_cpp.go / ast_java.go 在 init() 中调用。
func registerSymbolParser(langName string, factory func() SymbolParser)

// newSymbolParser 按语言取 AST 解析器；未注册返回 nil（触发正则兜底）。
func newSymbolParser(langName string) SymbolParser
```

```go
// ---- model.go（扩展） ----

type Function struct {
    Name          string   `json:"name"`
    QualifiedName string   `json:"qualified_name,omitempty"` // 新增
    Owner         string   `json:"owner,omitempty"`          // 新增
    File          string   `json:"file,omitempty"`
    LineStart     int      `json:"line_start,omitempty"`
    LineEnd       int      `json:"line_end,omitempty"`
    Calls         []string `json:"calls,omitempty"`
}

type Class struct { // 新增
    Name          string `json:"name"`
    QualifiedName string `json:"qualified_name,omitempty"`
    Kind          string `json:"kind,omitempty"` // class/struct/interface/enum
    LineStart     int    `json:"line_start,omitempty"`
    LineEnd       int    `json:"line_end,omitempty"`
}

type ProgramModel struct {
    ProgramID    string       `json:"program_id,omitempty"`
    Language     string       `json:"language,omitempty"`
    ParseEngine  string       `json:"parse_engine,omitempty"` // 新增: ast | regex
    Modules      []Module     `json:"modules,omitempty"`
    Classes      []Class      `json:"classes,omitempty"`      // 新增
    Namespaces   []string     `json:"namespaces,omitempty"`   // 新增
    Dependencies []Dependency `json:"dependencies,omitempty"`
}

// ParseModel 入口：内部按语言路由，保留正则兜底（签名不变）。
func ParseModel(src string, lang Language, programID, file string) ProgramModel
```

```go
// ---- controlplane/dto.go（扩展） ----

type FunctionInfo struct {
    Name          string   `json:"name"`
    QualifiedName string   `json:"qualified_name,omitempty"` // 新增
    Owner         string   `json:"owner,omitempty"`          // 新增
    LineStart     int      `json:"line_start,omitempty"`
    LineEnd       int      `json:"line_end,omitempty"`
    Calls         []string `json:"calls,omitempty"`
}

type DiscoveryReport struct {
    // ...（既有字段不变）
    ParseEngine string `json:"parse_engine,omitempty"` // 新增
}
```

### 3.3 关键提取算法（实现要点）

**C++ `CppSymbolParser.Parse`**（遍历 `function_definition` / `class_specifier` / `namespace_definition` / `preproc_include` / `call_expression`）：

1. **函数名**：进入 `function_declarator`，按名字子节点类型取：
   - `identifier` → 简单名（自由/模板/命名空间函数）
   - `field_identifier` → 成员函数名（类内 inline）
   - `qualified_identifier` → 类外成员定义，取**末段**为简单名、**首段**为 Owner（如 `A::sum`）
   - `operator_name` → `operator<<`（取节点原文）
   - `destructor_name` → `~A`
2. **Owner/QualifiedName**：沿祖先链收集 `namespace_definition`（`namespace_identifier`）与 `class_specifier`（`type_identifier`），按 `::` 拼接；Java 用 `.`。
3. **LineStart**：若 `function_definition` 的祖先含 `template_declaration`，用 `template_declaration.StartByte()`；否则用 `function_definition.StartByte()`（同时覆盖 `friend_declaration` 内的 operator）。
4. **LineEnd**：`function_definition.EndByte()`（exclusive）换算行号。
5. **调用**：在函数体内（`BodyStartByte..BodyEndByte`）收集 `call_expression`，callee 按形态取标识符：`identifier`/`field_expression`（取 `.` 后的 field）/`qualified_identifier`（取末段）/`template_function`（取内部 identifier）；与「本程序函数简单名集合」求交，按出现序去重。**不再用 `\b(ident)\s*\(` 全量正则**，故成员访问/类型名/模板参数不会误报。
6. **依赖**：收集 `preproc_include`，`system_lib_string` 取 `<...>` 内文、`string_literal` 取 `"..."` 内文；含条件编译块内；按出现序去重。

**Java `JavaSymbolParser.Parse`**（遍历 `method_declaration` / `constructor_declaration` / `class_declaration` / `interface_declaration` / `enum_declaration` / `import_declaration` / `method_invocation`）：

1. **方法名**：`method_declaration` 的 `name:` 字段（`identifier`）；构造器用 `constructor_declaration` 的 `name:`（类名）。
2. **Owner/QualifiedName**：沿 `class_declaration`（含内部类）祖先链收集类名，`. ` 拼接 → `Main.Inner.innerSum`。
3. **LineStart**：直接用 `method_declaration.StartByte()`（已含 `@Override` 等前置注解）。
4. **调用**：`method_invocation` 的 callee 取 `name:` 字段；`this.method()`/`obj.method()` 均映射到 method 简单名；与程序方法名集合求交、去重。
5. **依赖**：`import_declaration` 的 `scoped_identifier` 全文 + 若含 `asterisk` 子节点则追加 `.*`（`import java.util.*;` → `java.util.*`）；`static` 修饰不影响取值。

**公共 `ast.go`**：`lineOfByte(src, off)`（复用现有 `lineOf` 语义）、`nodeText(src, n)`、递归命名节点遍历、`dedupOrdered([]string)`。

---

## 4. 程序调用流程（时序图）

```mermaid
sequenceDiagram
    participant Adapter as cppadapter / javaadapter
    participant PM as ParseModel
    participant R as parseModelAST
    participant SP as CppSymbolParser / JavaSymbolParser
    participant TS as gotreesitter Parser
    participant RX as parseFunctions + parseDependencies（正则兜底）

    Adapter->>PM: ParseModel(src, CppLang/JavaLang, programID, file)
    PM->>R: lang ∈ {cpp, java}？
    alt cpp / java
        R->>SP: newSymbolParser(lang).Parse(src)
        SP->>TS: parser.Parse([]byte(src))
        TS-->>SP: Tree（root node）
        SP->>SP: 遍历 AST：函数/类/命名空间/依赖/调用
        SP-->>R: *SymbolTable
        alt 无 error 且 !HasError 且 (函数数>0 或 正则函数数==0)
            R->>R: SymbolTable → ProgramModel（ParseEngine=ast）
            R-->>PM: model(ast)
        else 解析失败 / 语法错误 / 疑似漏提取
            R->>RX: parseFunctions + parseDependencies（现有正则）
            RX-->>R: 正则结果
            R-->>PM: model(ParseEngine=regex)
        end
    else go / python
        PM->>RX: parseFunctions + parseDependencies
        RX-->>PM: 正则结果（ParseEngine=regex）
    end
    PM-->>Adapter: ProgramModel（函数 + 归属 + 调用 + 依赖 + parse_engine）
```

---

## 5. 任务列表（有序 + 依赖，可独立验收）

> 遵循「≤5 任务、首任务=基础设施、每任务≥3 文件、按功能模块分组」铁律。

| 任务 | 名称 | 源文件 | 依赖 | 优先级 |
|---|---|---|---|---|
| **T01** | 基础设施 + SymbolParser 抽象层 | `go.mod`、`go.sum`、`internal/adapter/sourceutil/symbol.go`、`internal/adapter/sourceutil/ast.go` | — | P0 |
| **T02** | ProgramModel 扩展 + 路由骨架 + 降级 + DTO 透传 | `model.go`、`internal/controlplane/dto.go`、`internal/controlplane/programs.go` | T01 | P0 |
| **T03** | C++ AST 解析器 + fixture | `ast_cpp.go`、`ast_cpp_test.go`、`testdata/cpp/*.cpp` | T01 | P0 |
| **T04** | Java AST 解析器 + fixture | `ast_java.go`、`ast_java_test.go`、`testdata/java/*.java` | T01 | P0 |
| **T05** | G1-G4 回归验收 + 全量构建测试 | `sourceutil/model_test.go`（或 `ast_regression_test.go`）、`cppadapter/cppadapter_test.go`、`javaadapter/javaadapter_test.go`、`docs/design/cpp-java-ast-design.md`（验收记录） | T02, T03, T04 | P0 |

**各任务验收标准：**

- **T01**：`go get github.com/odvcencio/gotreesitter@v0.58.0 && go mod tidy` 后 `CGO_ENABLED=0 go build ./...` 通过；`symbol.go`/`ast.go` 编译通过，`newSymbolParser("cpp"|"java")` 未注册时返回 nil；`go list -f '{{if .CgoFiles}}{{.ImportPath}}{{end}}' -deps ./...` 无输出（零 cgo）。
- **T02**：`go test ./internal/controlplane/...` 通过；Go/Python 程序（go-demo/py-demo）行为回归不变（ParseEngine=regex）；`FunctionInfo` 新增字段 `omitempty`，旧 JSON 兼容。
- **T03**：`go test ./internal/adapter/sourceutil -run TestCpp` 通过；解析「模板+重载+命名空间+成员函数+operator<<+条件 include」fixture，断言：重载 `sum` 全部保留（≥2 个同名 Function）、`QualifiedName` 正确、LineStart/End 精确、`main` 调用 `sum`、include 召回 100%。
- **T04**：`go test ./internal/adapter/sourceutil -run TestJava` 通过；解析「注解+泛型+内部类+static import+通配 import」fixture，断言：`@Override` 方法的 LineStart 含注解行、`Main.Inner.innerSum` 限定名正确、`import java.util.*` 与 static import 召回。
- **T05**：`make build` + `make test`（`CGO_ENABLED=0`）全绿；G1-G4 表驱动用例固化；6 个程序（go-demo/py-demo/cpp-demo/java-demo/starrocks/pulsar）Discover 回归不报错。

---

## 6. 共享知识（工程师必读）

- **CGO_ENABLED=0 铁律**：所有构建/测试必须 `CGO_ENABLED=0`；禁止引入 libclang / smacker/tree-sitter cgo 绑定 / JVM。
- **AST 失败不 panic**：`Parse` 返回 error 或 `RootNode().HasError()` 为真时，静默降级正则并标记 `parse_engine=regex`，绝不让解析错误冒泡到 API 层。
- **Go/Python 零影响**：`GoLang`/`PythonLang` 不注册 AST 解析器，`newSymbolParser` 返回 nil，走原正则路径，`ParseEngine=regex`。
- **gotreesitter 依赖引入**：`go.mod` 新增 `github.com/odvcencio/gotreesitter v0.58.0`（传递依赖 `golang.org/x/sync`、`gopkg.in/yaml.v3`）。若构建环境无法访问 `proxy.golang.org`，可临时 `GOPROXY=https://goproxy.cn,direct`。
- **调用关系仍为「简单名」粒度**：`Function.Calls` 仍存简单名（与现有 `indexFunctions` 按 Name 索引、`SliceContext` 逻辑兼容）。**重载消歧（区分 `sum(int)`/`sum(long)`）依赖参数类型解析，属 P1/P2**，本期保证「不丢失、不串函数」（同名重载各自成独立 Function，调用边至少命中其一，不映射到异名函数）。
- **行号口径**：`LineStart`/`LineEnd` 均为 1-based；`LineEnd` 为函数体右括号所在行（与现有 `lineOf(bodyEnd)` 口径一致）。
- **JSON 兼容**：所有新增字段 `omitempty`，旧客户端/旧测试不受影响。
- **不破坏 controlplane 不依赖领域包铁律**：AST 引擎仅存在于 `sourceutil`，`controlplane` 只消费 `ProgramModel`/`FunctionInfo`。

---

## 7. 待明确事项（对 PRD 5 个 Open Questions 的决策）

| # | PRD 问题 | 本设计决策 |
|---|---|---|
| 1 | 纯 Go tree-sitter 选型与 Go 版本 | ✅ **采用 `gotreesitter v0.58.0`**（已实测 Go 1.22 兼容、零 cgo、C++/Java external scanner 完整）。**不升级 Go 版本**，不采用 malivvan（需 Go 1.23+）。无致命缺口，无需自写递归下降兜底 |
| 2 | grammar 引入方式 | ✅ **随模块内嵌编译好的 grammar blob**（`Language()` 首次调用反序列化）。**无额外生成步骤、无运行时加载**。体积 +~16MB 可接受；体积优化（build tags / 外置 blob）列入 P2 |
| 3 | C++ 解析范围 | ✅ **仅解析单 `.cpp`/`.cc` 文件，不跟随 `#include` 解析头文件**。理由：当前 adapter 仅处理单文件 `examples/cpp-demo/main.cpp`；头文件解析需跨文件符号表，工作量成倍放大，列入后续（P2/未来版本） |
| 4 | parse_engine 是否贯穿 | ✅ **贯穿到 `DiscoveryReport.parse_engine`**（`omitempty`），供前端徽标展示 + 内部结构化降级日志（P1-4 补日志） |
| 5 | 性能预算 | ✅ 单文件全量 AST 解析预期 **<50ms**（纯 Go 运行时，实测毫秒级）；**本期不做缓存/并发解析**，parser 实例做包级缓存复用；增量解析缓存（P2-1）与 StarRocks/Pulsar 大仓库扩展留待后续 |

---

## 8. 任务依赖图（Mermaid）

```mermaid
graph TD
    T01[T01 基础设施 + SymbolParser 抽象层]
    T02[T02 ProgramModel 扩展 + 路由 + 降级 + DTO]
    T03[T03 C++ AST 解析器 + fixture]
    T04[T04 Java AST 解析器 + fixture]
    T05[T05 G1-G4 回归验收 + 全量构建测试]

    T01 --> T02
    T01 --> T03
    T01 --> T04
    T02 --> T05
    T03 --> T05
    T04 --> T05
```

> T02 / T03 / T04 仅依赖 T01，可并行；T05 为集成验收收口。依赖链浅，符合「尽量独立」原则。
