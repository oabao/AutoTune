package agent

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// 本文件是「编码环节的 TDD 安全检查」：测试用例文件的 hash 快照与比对。
//
// # 为什么必须有这一层（安全底线，不是锦上添花）
//
// 编码 agent 拿到的是**可以随意改文件的权限**。它能改源码，也能改测试；一旦它把测试改松
// （删断言、放宽阈值、跳过用例），平台随后跑的「正确性验证」依然会绿 —— 但那绿的是一份
// 被改过的判据，等于用假证据通过了门禁。这类失败不会报错，只会让报告里出现一个「通过了
// 所有检查、但实际把功能改坏了」的候选。
//
// 因此规则很简单：**测试用例属于平台，不属于候选**。编码前后各取一次快照，只要有任何一个
// 测试文件被改动（内容变化 / 删除 / 新增），候选直接拒绝，不进入构建与评测。
//
// # TDD 的边界（用户明确要求，别扩大到其它环节）
//
// TDD 只在**编码环节**使用：目的是保证「改完之后功能仍然正确」，用固定用例判定。
// 瓶颈分析（ANALYZING）、根因假设（PLANNING）、评测（EVALUATING）都不是 TDD ——
// 那三处的正确性由「外层实验循环」验证（改完跑实验、不达标继续迭代），不是靠测试用例。

// testDirNames 是「测试用例目录」的常见约定（整棵子树都算测试资产）。
//
// 只作为**判断文件是不是测试**的依据，与「该调什么参数」「该怎么优化」无关 ——
// 它不含任何针对具体程序/参数的特判。
var testDirNames = map[string]bool{
	"test": true, "tests": true, "__tests__": true, "spec": true, "specs": true,
	"testdata": true, "testData": true,
}

// testFileGlobs 是「测试用例文件」的常见命名约定（按后缀/前缀匹配，大小写不敏感）。
var testFileSuffixes = []string{
	"_test.go", "_test.rs", "_test.py", "_test.rb", "_test.php", "_test.exs",
	".test.js", ".test.jsx", ".test.ts", ".test.tsx", ".test.mjs", ".test.cjs",
	".spec.js", ".spec.jsx", ".spec.ts", ".spec.tsx", ".spec.mjs",
	"test.cs", "tests.cs", "test.java", "tests.java", "test.kt", "tests.kt",
	".bats",
}

// testFilePrefixes 是「测试用例文件」的常见前缀（如 Python 的 test_xxx.py）。
var testFilePrefixes = []string{"test_", "it_", "spec_"}

// skipSnapshotDirs 是遍历时直接跳过的目录。
//
// `.rsi` 必须跳：平台自己往里写证据（evidence 里含 cpuprofile，动辄几十 MB），
// 每次快照去哈希它既慢又没有意义。其余是构建产物与依赖目录。
var skipSnapshotDirs = map[string]bool{
	".git": true, ".rsi": true, ".hg": true, ".svn": true,
	"node_modules": true, "vendor": true, "dist": true, "build": true,
	"target": true, ".venv": true, "venv": true, "__pycache__": true,
	".next": true, ".nuxt": true, "coverage": true,
}

// isTestPath 判断相对路径是否属于「测试用例文件」。
func isTestPath(rel string) bool {
	slashed := filepath.ToSlash(rel)
	lower := strings.ToLower(slashed)

	// 1. 位于测试目录之下（test/ tests/ __tests__/ spec/ testdata/）。
	for _, seg := range strings.Split(lower, "/") {
		if testDirNames[seg] {
			return true
		}
	}
	// 2. 文件名命中测试命名约定。
	base := lower
	if i := strings.LastIndex(base, "/"); i >= 0 {
		base = base[i+1:]
	}
	for _, suffix := range testFileSuffixes {
		if strings.HasSuffix(base, suffix) {
			return true
		}
	}
	for _, prefix := range testFilePrefixes {
		if strings.HasPrefix(base, prefix) {
			return true
		}
	}
	return false
}

// snapshotTestFiles 采集 root 下所有测试用例文件的内容 hash。
//
// 返回的 map 是「相对路径 → sha256 十六进制」。遍历失败不会中断（单个文件读不到就跳过）：
// 快照的用途是「发现变化」，少数文件读不到只会让覆盖略微变窄，而把整轮优化停掉代价更大。
func snapshotTestFiles(root string) map[string]string {
	out := map[string]string{}
	if strings.TrimSpace(root) == "" {
		return out
	}
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil // 单项不可读不影响整体快照
		}
		name := d.Name()
		if d.IsDir() {
			if skipSnapshotDirs[name] || (strings.HasPrefix(name, ".") && name != "." && name != ".." && name != ".github") {
				return filepath.SkipDir
			}
			return nil
		}
		rel, rerr := filepath.Rel(root, path)
		if rerr != nil {
			return nil
		}
		if !isTestPath(rel) {
			return nil
		}
		if sum, herr := fileSHA256(path); herr == nil {
			out[filepath.ToSlash(rel)] = sum
		}
		return nil
	})
	return out
}

// changedTestFiles 比对两份快照，返回「被改动 / 删除 / 新增」的测试文件（已排序，便于展示）。
func changedTestFiles(before, after map[string]string) []string {
	var changed []string
	for path, sum := range before {
		next, ok := after[path]
		switch {
		case !ok:
			changed = append(changed, path+"（被删除）")
		case next != sum:
			changed = append(changed, path+"（内容被修改）")
		}
	}
	for path := range after {
		if _, ok := before[path]; !ok {
			changed = append(changed, path+"（新增）")
		}
	}
	sort.Strings(changed)
	return changed
}

// fileSHA256 计算文件内容的 sha256（流式读取，避免把大文件整个读进内存）。
func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// tddGuard 在一次编码前后各取一次测试文件快照，并给出「是否被篡改」的判定。
//
// 用一个有名字的类型收起三步（快照 → 编码 → 比对），是为了让调用点只有两行，
// 不会出现「有人只写了快照忘了比对」这种半截防线。
type tddGuard struct {
	root   string
	before map[string]string
}

// newTDDGuard 在编码动作**之前**调用。
func newTDDGuard(root string) *tddGuard {
	return &tddGuard{root: root, before: snapshotTestFiles(root)}
}

// tracked 返回本次纳入保护的测试文件数量（0 表示该项目没有测试用例文件）。
func (g *tddGuard) tracked() int {
	if g == nil {
		return 0
	}
	return len(g.before)
}

// verify 在编码动作**之后**调用，返回被篡改的测试文件（空表示没动过）。
func (g *tddGuard) verify() []string {
	if g == nil {
		return nil
	}
	return changedTestFiles(g.before, snapshotTestFiles(g.root))
}

// tddViolationError 构造「候选因篡改测试被拒」的错误（文案要能直接看懂怎么回事）。
func tddViolationError(changed []string) error {
	return fmt.Errorf("拒绝该源码候选：编码 agent 修改了测试用例文件（%s）。"+
		"测试用例是平台的判据，不属于候选；改动即拒，避免用被放松的测试通过正确性验证",
		strings.Join(changed, "、"))
}
