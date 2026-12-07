// Package corehygiene 是平台定位（docs/architecture/platform-positioning.md §10.1/§10.2）
// 的机械执法者：`internal/` 下的 Core 目录不得出现具体产品名（starrocks / pulsar），
// 且 Core 包不得依赖具体 Adapter 或 Composition Root（bootstrap）。
//
// 设计要点（施工依据 docs/governance/p7a-design.md）：
//
//  1. 扫描用 stdlib `go/ast` + `go/parser`，不用 `go list -deps`（本项目 go 不在标准 PATH，
//     且需要「哪个文件制造了这条边」的信息，见 §4.2）。
//  2. 判定按**多重集**比对身份指纹，指纹**不含行号**（§3.1/§3.2）：
//     无关提交（插空行、挪函数）不得产生假红。
//  3. `added` 与 `removed` **都**判 FAIL（§3.3）。只拦新增的话，「删旧增新」永远合法。
//  4. 任何信息不足（缺基线 / 缺 Core 目录 / 解析失败 / 0 文件）都返回 error 且 Status=ERROR。
//     **空扫描 ≠ 零违规**（§5.3）。
package corehygiene

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strings"
)

// checkedPackages 是**递归**扫描的 Core 包（含全部子目录与 *_test.go）。
//
// 依据 platform-positioning §10.1。
//
// 顺序**无关**：coreDirDigest 对每个清单**排序后**才算 hash，所以重排常量不会造成口径漂移。
// 但下面两件事**必须重生成基线**（否则判定报 ErrDirDigestMismatch）：
//
//  1. 增删目录 / 改名目录；
//  2. 把某个路径在 checkedPackages 与 checkedFlatDirs **之间移动**
//     —— 两组语义不同（递归 vs 只扫顶层），digest 里有显式分隔符会捕捉到这种移动。
//
// 消费点：scan / scanDeps 的路径构造；CoreDirDigest 的输入。
var checkedPackages = []string{
	"internal/controlplane",
	"internal/optimizer",
	"internal/benchmark",
	"internal/model",
	"internal/agent",
	"internal/worker",
	"internal/knowledge",
	"internal/meta",
	"internal/global",
	"internal/codingagent",
}

// checkedFlatDirs 只扫**该目录顶层** *.go，不下钻子目录。
//
// 为什么这样表达 adapter 的 Core 边界（而不是逐个列豁免目录）：
//   - internal/adapter/<product>/ 是领域 Adapter，本来该有产品名；
//   - internal/adapter/bootstrap/ 是 Composition Root；
//   - internal/adapter/sourceutil/ 是语言无关共享包；
//   - 未来新增 adapter/nginx/ 不应需要改守卫代码。
//
// 「凡子目录都不是 Core」是一条**规则**，比豁免名单更难被悄悄放宽。
//
// 消费点：scan / scanDeps 的路径构造；CoreDirDigest 的输入。
var checkedFlatDirs = []string{"internal/adapter"}

// exemptDirs 只是**声明**，不参与扫描路径构造；它的唯一消费者是
// TestExemptDirsAreActuallyExempt，用来防「写了一条豁免但实际不生效」的死豁免 ——
// 死豁免会让人误以为某个目录被守住了。
//
// 消费点：check_test.go 的 TestExemptDirsAreActuallyExempt（逐条断言真的没被扫到）。
var exemptDirs = []string{
	"internal/adapter/bootstrap",  // Composition Root：唯一允许 import 全部具体 Adapter 的接线层。豁免文本扫描 ≠ Core 可依赖它，见 deps.go。
	"internal/adapter/starrocks",  // 领域 Adapter：产品名是其职责（positioning §1.2「领域 Adapter 应该有」）。
	"internal/adapter/pulsar",     // 同上。
	"internal/adapter/sourceutil", // 语言无关源码工具包：零内部 import、零违规，被 controlplane/agent 合法引用。
	"internal/governance",         // 守卫自身：产品名词表必须写在这，否则扫不出来。它不在 Core 列表里，此处显式登记为「非 Core」。
	"cmd",                         // 进程入口，等同 Composition Root：main.go 必须点名内置产品做注册。
	"tests",                       // 验收用例层：允许保留真实 Adapter。
}

// productTokens 是小写形式的产品名词表。匹配前对候选文本 ToLower 后做 Contains。
//
// 为什么不用正则 `\b`：Go 正则里 `_` 是 word 字符，`\bstarrocks\b` 匹配不上
// `starrocks_be_engine_requests_total`（仓库里存在 20+ 条此类），会静默漏掉。
//
// 消费点：scan 的 matchAll（C1/C2/C3 三处）；面板 by_token 分布的取值域。
var productTokens = []string{"starrocks", "pulsar"}

// modulePrefix 是本模块在 import path 里的前缀。依赖边扫描只认本模块内部的 import。
//
// 消费点：buildImportGraph（把 import path 转成仓库相对目录）、isForbiddenTarget。
const modulePrefix = "rsi-platform/"

// coreDirDigest 对「Core 目录口径」做 sha256 前 16 位。
//
// 三个刻意的设计点（改任何一点都要把版本号 dirs/v1 加一）：
//
//  1. **排副本、不就地排**：就地排序会让「常量声明顺序」与「实际扫描顺序」悄悄分叉，
//     后来人读常量列表时会误判扫描顺序。
//  2. **两组之间有显式分隔符 `--flat--`，它不是装饰**：没有它就存在一个真实漏洞 ——
//     同一个路径从 checkedFlatDirs 移到 checkedPackages（口径从「只扫顶层」变成「递归全部」）
//     会算出**同一个 digest**，于是口径变了而判定无感。分隔符把这个移动变成可见的 hash 差异。
//  3. **版本前缀 `dirs/v1`**：改拼接方案时把它 +1，可让全部旧基线立刻报 ErrDirDigestMismatch，
//     而不是算出一个「碰巧不同」的 digest 让人去猜哪里变了。
//
// 消费点：Check 的口径漂移判定（与基线 core_dir_digest 比对）；基线生成；面板「口径指纹」。
func coreDirDigest(packages, flatDirs []string) string {
	pkgs := append([]string(nil), packages...)
	flats := append([]string(nil), flatDirs...)
	sort.Strings(pkgs)
	sort.Strings(flats)

	h := sha256.New()
	h.Write([]byte("corehygiene/dirs/v1\n"))
	h.Write([]byte(strings.Join(pkgs, "\n")))
	h.Write([]byte("\n--flat--\n"))
	h.Write([]byte(strings.Join(flats, "\n")))
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// CoreDirDigest 是**默认口径**的口径指纹（供基线与面板使用）。
//
// 消费点：Check 的口径漂移判定；baseline_update_test.go 的基线生成；面板「口径指纹」。
func CoreDirDigest() string {
	return coreDirDigest(checkedPackages, checkedFlatDirs)
}
