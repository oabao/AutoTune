package adapterwiring

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 本文件是「8 个适配器的配置合并必须一致」的静态守卫。
//
// # 为什么要用「读源码断言」这种丑办法，而不是逐个调用一遍
//
// 逐个调用需要给每个语言准备一份合法的参数（参数名、类型、取值都不同），而且部分适配器
// 在 ApplyConfiguration 里还会写工程文件（rust 改 Cargo.toml）—— 测试会变成一个
// 「每加一个适配器就要补一段固件」的维护负担，最后没人愿意加。
//
// 而这里要守的规则只有一条、且是**形状**上的：合并必须走 adapter.ApplyConfig，
// 不许再出现「往 ctx.Configuration 里逐键赋值」。静态断言恰好能精确表达它：
// 新增适配器照抄老代码时会立刻变红，比任何文档都可靠。
//
// 行为的正确性由 config_test.go 的 TestApplyConfig* 负责，两者互补：
// 那组证明「工具函数是对的」，这组证明「所有人都用了它」。

// adapterDir 是 internal/adapter 的相对路径（go test 的工作目录是包目录 = tests/adapterwiring,
// 故仓库根是 "../.."）。
//
// 为什么必须是常量而不是散在各处的字面量：本文件用「读源码文本」的方式守卫形状，
// 路径写错不会静默变绿 —— 它会在 os.ReadDir / os.ReadFile 处直接 t.Fatalf 变红。
const adapterDir = "../../internal/adapter"

// adapterApplyConfigFiles 是所有实现了 ApplyConfiguration 且会写 ctx.Configuration 的适配器。
//
// pulsar / starrocks 不在列表里：它们的 ApplyConfiguration 改写的是**远端集群配置**
// （broker / FE / BE），不碰 ctx.Configuration，因此不存在本类污染。
var adapterApplyConfigFiles = []string{
	"cppadapter/cppadapter.go",
	"csharpadapter/csharpadapter.go",
	"goadapter/goadapter.go",
	"javaadapter/javaadapter.go",
	"jsadapter/jsadapter.go",
	"phpadapter/phpadapter.go",
	"pyadapter/adapter.go",
	"rustadapter/rustadapter.go",
}

// inPlaceMergePatterns 是「原地改共享 map」的代码形状（历史上 8 个适配器全都长这样）。
var inPlaceMergePatterns = []string{
	"ctx.Configuration[k] = v",
	"ctx.Configuration[name] = value",
	"ctx.Configuration[k] = value",
}

// TestAllAdaptersUseApplyConfig 断言每个适配器都通过 ApplyConfig 合并，且不再原地赋值。
func TestAllAdaptersUseApplyConfig(t *testing.T) {
	for _, rel := range adapterApplyConfigFiles {
		path := filepath.Join(adapterDir, filepath.FromSlash(rel))
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("读取 %s 失败: %v", rel, err)
		}
		src := string(data)

		// 1. 必须调用统一入口（漏掉就会出现第 9 种合并方式）。
		if !strings.Contains(src, "ApplyConfig(ctx,") {
			t.Errorf("%s 没有调用 adapter.ApplyConfig —— 配置合并必须收口到一处（理由见 config.go）", rel)
		}
		// 2. 不许再原地写 ctx.Configuration（会污染所有共享该 ctx 的环节）。
		for _, pattern := range inPlaceMergePatterns {
			if strings.Contains(src, pattern) {
				t.Errorf("%s 仍在原地改 ctx.Configuration（%q）—— 这会让后面的候选与源码优化继承前面的配置", rel, pattern)
			}
		}
	}
}

// domainConfigAdapters 是「ApplyConfiguration 改的是远端集群、不碰 ctx.Configuration」的适配器。
//
// 显式列出来（而不是让扫描逻辑去猜），是因为「它为什么不算」本身就是需要被记录的知识；
// 下面同时断言它们确实没有合并动作，避免这份清单变成「漏检的白名单」。
var domainConfigAdapters = map[string]string{
	"pulsar/pulsar.go":       "改远端 broker 配置（ApplyBrokerConfig），不写 ctx.Configuration",
	"starrocks/starrocks.go": "改远端 FE/BE 配置，不写 ctx.Configuration",
	// 外部插件代理：请求转发给独立进程，本进程里不碰 ctx.Configuration
	// （插件侧的合并由插件自己负责，平台无法也不该在这里断言）。
	"remote/remote_adapter.go": "转发给外部插件进程，本地不写 ctx.Configuration",
}

// TestApplyConfigFileListIsComplete 防止「新增适配器忘了加进上面的列表」。
//
// 扫描全部 adapter 包，找出所有定义了 ApplyConfiguration 的实现，要求它要么在
// 一致性检查列表里，要么在「不碰 ctx.Configuration」的显式清单里 —— 两者都不在就报错，
// 意味着一致性检查悄悄漏掉了一个适配器。
func TestApplyConfigFileListIsComplete(t *testing.T) {
	entries, err := os.ReadDir(adapterDir)
	if err != nil {
		t.Fatalf("读取适配器目录失败: %v", err)
	}
	listed := make(map[string]bool, len(adapterApplyConfigFiles))
	for _, rel := range adapterApplyConfigFiles {
		listed[rel] = true
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		pkg := e.Name()
		files, derr := os.ReadDir(filepath.Join(adapterDir, pkg))
		if derr != nil {
			continue
		}
		for _, f := range files {
			if f.IsDir() || !strings.HasSuffix(f.Name(), ".go") || strings.HasSuffix(f.Name(), "_test.go") {
				continue
			}
			data, rerr := os.ReadFile(filepath.Join(adapterDir, pkg, f.Name()))
			if rerr != nil {
				continue
			}
			src := string(data)
			if !strings.Contains(src, ") ApplyConfiguration(") {
				continue
			}
			hit := pkg + "/" + f.Name()
			if listed[hit] {
				continue
			}
			if reason, ok := domainConfigAdapters[hit]; ok {
				// 清单里的适配器必须真的没有合并动作，否则这份清单就成了漏检借口。
				for _, pattern := range inPlaceMergePatterns {
					if strings.Contains(src, pattern) {
						t.Errorf("%s 被标为「不写 ctx.Configuration」（%s），但发现 %q", hit, reason, pattern)
					}
				}
				continue
			}
			t.Errorf("检测到 %s 实现了 ApplyConfiguration，但没有纳入一致性检查 —— "+
				"请把它加入 adapterApplyConfigFiles，或在 domainConfigAdapters 里写明为什么不需要", hit)
		}
	}
}
