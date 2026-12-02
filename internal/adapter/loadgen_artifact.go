package adapter

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// 本文件把「平台随包发布的内置压测器产物」接到 {{loadgen}} 占位符上。
//
// 产物由 Makefile 的 build-loadgen 目标生成（cmd/rsi-loadgen），命名与清单格式都是
// `shasum -a 256` 原样输出，因此解析必须按「行 → 两字段」而不是拼字符串：
//
//	675fe2ab…142a  bin/rsi-loadgen-linux_amd64
//	84261dce…0cca5  bin/rsi-loadgen-linux_arm64
//	ef7756e3…b57f0  bin/rsi-loadgen-darwin_arm64
//
// # 为什么 bin/ 不入库，本文件就必须容忍「找不到」
//
// 清单的 hash 输入包含 Go toolchain 版本与路径信息（-trimpath 后仍随版本变化），
// 把清单入库会让「用不同 toolchain 构建的人」必然撞上 hash 不匹配的假失败。
// 因此：**文件不存在 = 没有产物 = 正常情况**（返回 (nil, nil)，由调用方降级到
// Adapter 自带命令并 emit 事件）；只有「文件在、hash 不对」才是错误（防篡改）。
//
// # 平台判定
//
// client 是 docker 时产物要跑在容器里 → 必须用**镜像**平台（容器几乎总是 linux）；
// 直接拿宿主 GOOS 去选产物会选中 darwin 二进制，进容器必然 `exec format error`。
// 镜像平台靠 `docker image inspect` 读；读不到（镜像未拉取）时按
// 「容器 = linux + 宿主架构」推断，这是同机 docker 的常态。

// 内置压测器产物相关常量。
const (
	// LoadgenArtifactPrefix 是产物文件名前缀（Makefile 的 build-loadgen 产出）。
	LoadgenArtifactPrefix = "rsi-loadgen-"
	// LoadgenManifestName 是 sha256 清单文件名。
	LoadgenManifestName = "rsi-loadgen.sha256"
	// LoadgenDirEnv 显式指定产物目录（bin 目录）；设置后**只**搜该目录。
	//
	// 「设置后只搜该目录」是刻意的：部署时产物位置应当确定，随机回落到
	// 「可执行文件旁边的 bin/」会让线上行为依赖部署方式（极易出现
	// 「开发机好用、容器镜像里悄悄降级」）。单测也靠它隔离仓库里真实存在的 bin/。
	LoadgenDirEnv = "RSI_LOADGEN_DIR"
	// LoadgenContainerPath 是产物在客户端容器内的只读挂载点。
	LoadgenContainerPath = "/rsi/bin/rsi-loadgen"
	// loadgenRootSearchDepth 是从可执行文件目录 / CWD 向上回溯的层数。
	loadgenRootSearchDepth = 4
	// loadgenManifestFields 是清单每行的字段数（hash + 路径）。
	loadgenManifestFields = 2
)

// sha256HexLen 是 sha256 十六进制串的长度。
const sha256HexLen = 64

// LoadgenArtifact 是一个可用于当前环境的 rsi-loadgen 产物。
type LoadgenArtifact struct {
	// Path 是宿主绝对路径（也是挂载源）。
	Path string
	// Name 是产物文件名（如 rsi-loadgen-linux_amd64）。
	Name string
	// SHA256 是清单里声明的十六进制摘要（已校验与文件一致）。
	SHA256 string
}

// Mount 返回把该产物送进客户端容器的只读挂载。
func (a *LoadgenArtifact) Mount() EnvMount {
	if a == nil {
		return EnvMount{}
	}
	return EnvMount{
		HostPath:      a.Path,
		ContainerPath: LoadgenContainerPath,
		ReadOnly:      true,
	}
}

// CommandFor 返回该产物在给定客户端环境里的可执行路径。
//
// docker → 容器内挂载点（配合 Mount 使用）；local → 宿主路径。
func (a *LoadgenArtifact) CommandFor(clientEnv *Environment) string {
	if a == nil {
		return ""
	}
	if effectiveKind(clientEnv) == EnvDocker {
		return LoadgenContainerPath
	}
	return a.Path
}

// ResolveLoadgen 按客户端环境平台选产物并校验 sha256。
//
// 返回 (nil, nil) 表示「无可用产物」——调用方据此降级到 Adapter 自带命令并 emit 事件，
// 这不是错误。校验失败（hash 不匹配 / 清单格式异常）必须返回 error（防篡改），
// 不得静默降级：静默降级会让「产物被换掉」变成「压测悄悄换了客户端」这种无痕事故。
//
// 已知无产物平台：`darwin/amd64`（Makefile 的 build-loadgen 只构建
// linux_amd64 / linux_arm64 / darwin_arm64）。Intel Mac 上跑 local serve 评测会降级到
// Adapter 自带命令，这是**预期行为，不是缺陷**；容器内（linux）评测不受影响。
func ResolveLoadgen(clientEnv *Environment) (*LoadgenArtifact, error) {
	goos, goarch := loadgenPlatform(clientEnv)
	return resolveLoadgenArtifact(goos, goarch, loadgenRoots())
}

// init 把产物选择器注册到 {{loadgen}} 的解析点（eval_network.go 的 loadgenCommandResolver）。
//
// 用 init 而不是让每个调用方显式注册：漏注册的表现是「容器里找不到 rsi-loadgen」，
// 而这只有在真机跑压测时才暴露；注册一次即可保证所有入口一致。
func init() {
	loadgenCommandResolver = resolveLoadgenForWindow
}

// resolveLoadgenForWindow 是 {{loadgen}} 的生产解析器。
//
//   - 有产物 → 命令 + 只读挂载（docker）或宿主路径（local）；
//   - 无产物 → 回落到 RSI_LOADGEN_BIN / 裸名，**不报错**（F-补5 的降级路径）；
//   - 校验失败 → 报错，不降级（防篡改）。
func resolveLoadgenForWindow(env *Environment, workDir string) (*loadgenResolution, error) {
	artifact, err := ResolveLoadgen(env)
	if err != nil {
		return nil, err
	}
	if artifact == nil {
		command, fallbackErr := defaultLoadgenCommand(env, workDir)
		if fallbackErr != nil {
			return nil, fallbackErr
		}
		return &loadgenResolution{Command: command}, nil
	}
	resolution := &loadgenResolution{Command: artifact.CommandFor(env)}
	if effectiveKind(env) == EnvDocker {
		resolution.Mounts = []EnvMount{artifact.Mount()}
	}
	return resolution, nil
}

// loadgenPlatform 返回客户端环境的运行平台（GOOS / GOARCH 口径）。
func loadgenPlatform(clientEnv *Environment) (string, string) {
	if effectiveKind(clientEnv) == EnvDocker {
		if image := strings.TrimSpace(clientEnv.Image); image != "" {
			if imgOS, imgArch, ok := imagePlatform(image); ok {
				return imgOS, imgArch
			}
		}
		// 镜像未拉取 / inspect 失败：容器几乎总是 linux，架构随宿主。
		// （反例是宿主 darwin/arm64 上跑 --platform linux/amd64，此时产物架构不符，
		//  表现为 exec format error——比「静默用 darwin 产物」更容易被发现。）
		if runtime.GOOS != "linux" {
			return "linux", runtime.GOARCH
		}
		return runtime.GOOS, runtime.GOARCH
	}
	return runtime.GOOS, runtime.GOARCH
}

// imagePlatform 用 `docker image inspect` 读镜像平台；失败返回 ok=false。
func imagePlatform(image string) (string, string, bool) {
	out, err := runDocker(context.Background(), dockerInspectTimeout,
		"image", "inspect", "-f", "{{.Os}}/{{.Architecture}}", image)
	if err != nil {
		return "", "", false
	}
	parts := strings.SplitN(firstLine(out), "/", 2)
	if len(parts) != 2 {
		return "", "", false
	}
	imgOS := strings.TrimSpace(parts[0])
	imgArch := strings.TrimSpace(parts[1])
	if imgOS == "" || imgArch == "" {
		return "", "", false
	}
	return imgOS, imgArch, true
}

// loadgenRoots 返回待搜索的产物目录候选（按优先级，去重）。
//
// 顺序：RSI_LOADGEN_DIR（显式指定 → 只搜它）→ 可执行文件旁的 bin/ → CWD 及上层目录的 bin/。
// 之所以要向上回溯：`go test` / `go run` 的 CWD 是包目录，产物的 bin/ 在仓库根。
func loadgenRoots() []string {
	if dir := strings.TrimSpace(os.Getenv(LoadgenDirEnv)); dir != "" {
		return []string{dir}
	}
	roots := make([]string, 0, 8)
	if exe, err := os.Executable(); err == nil {
		base := filepath.Dir(exe)
		roots = append(roots, filepath.Join(base, "bin"), base)
	}
	if cwd, err := os.Getwd(); err == nil {
		dir := cwd
		for depth := 0; depth <= loadgenRootSearchDepth; depth++ {
			roots = append(roots, filepath.Join(dir, "bin"))
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
		}
	}
	seen := make(map[string]bool, len(roots))
	unique := make([]string, 0, len(roots))
	for _, root := range roots {
		if seen[root] {
			continue
		}
		seen[root] = true
		unique = append(unique, root)
	}
	return unique
}

// resolveLoadgenArtifact 在给定平台与目录候选里定位并校验产物。
//
// 语义：
//   - 任何候选目录里都没有清单 → (nil, nil)（bin/ 不入库，这是常态）；
//   - 清单存在但没有该平台的条目 → (nil, nil)（如 darwin/amd64）；
//   - 清单里有条目但文件不存在 → (nil, nil)（清单比产物旧，等价于「无产物」）；
//   - 清单格式异常 / 摘要不匹配 → error。
func resolveLoadgenArtifact(goos, goarch string, roots []string) (*LoadgenArtifact, error) {
	name := LoadgenArtifactPrefix + goos + "_" + goarch
	for _, root := range roots {
		// 归一为绝对路径：产物的 Path 同时是 docker -v 的挂载源，
		// 相对路径会被 docker 当成「卷名」而不是宿主路径（错误信息极不直观）。
		if abs, absErr := filepath.Abs(root); absErr == nil {
			root = abs
		}
		manifestPath := filepath.Join(root, LoadgenManifestName)
		blob, err := os.ReadFile(manifestPath)
		if err != nil {
			// 没有清单就是没有产物；权限等其它错误同样按「无产物」处理会更隐蔽，
			// 因此只有 IsNotExist / 目录不存在才跳过，其余错误如实上报。
			if isNotExist(err) {
				continue
			}
			return nil, fmt.Errorf("读取压测器清单 %s 失败: %w", manifestPath, err)
		}
		hashes, parseErr := parseLoadgenManifest(string(blob))
		if parseErr != nil {
			return nil, fmt.Errorf("压测器清单 %s 格式异常: %w", manifestPath, parseErr)
		}
		declared, ok := hashes[name]
		if !ok {
			// 该目录的清单里没有本平台条目：继续找下一个候选目录
			// （不同目录可能是不同版本/不同平台的产物集）。
			continue
		}
		artifactPath := filepath.Join(root, name)
		if _, statErr := os.Stat(artifactPath); statErr != nil {
			if isNotExist(statErr) {
				return nil, nil
			}
			return nil, fmt.Errorf("检查压测器产物 %s 失败: %w", artifactPath, statErr)
		}
		actual, sumErr := fileSHA256(artifactPath)
		if sumErr != nil {
			return nil, fmt.Errorf("计算压测器产物摘要失败（%s）: %w", artifactPath, sumErr)
		}
		if !strings.EqualFold(actual, declared) {
			return nil, fmt.Errorf(
				"压测器产物 %s 的 sha256 与清单不符（清单 %s，实际 %s）：产物可能被替换或清单过期，请重新执行 make build-loadgen",
				artifactPath, declared, actual)
		}
		return &LoadgenArtifact{Path: artifactPath, Name: name, SHA256: actual}, nil
	}
	return nil, nil
}

// parseLoadgenManifest 解析 `shasum -a 256` 格式的清单（按 filepath.Base 建索引）。
//
// 格式：每行 `<64hex><两个空格><路径>`；`shasum -b`（二进制模式）会在路径前加 '*'，
// 这里一并兼容。空行忽略；字段数不足或摘要长度不对一律报错——
// 静默跳过格式坏行会让「清单被截断」表现为「无产物」，从而悄悄降级。
func parseLoadgenManifest(text string) (map[string]string, error) {
	hashes := make(map[string]string, 4)
	for _, rawLine := range strings.Split(text, "\n") {
		line := strings.TrimSpace(strings.TrimSuffix(rawLine, "\r"))
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < loadgenManifestFields {
			return nil, fmt.Errorf("行 %q 缺少路径字段（期望 `<hash>  <path>`）", line)
		}
		digest := strings.ToLower(fields[0])
		if len(digest) != sha256HexLen {
			return nil, fmt.Errorf("行 %q 的摘要长度不是 %d", line, sha256HexLen)
		}
		if _, err := hex.DecodeString(digest); err != nil {
			return nil, fmt.Errorf("行 %q 的摘要不是合法十六进制: %w", line, err)
		}
		// 只取 Base：清单里的路径带 bin/ 前缀（如 bin/rsi-loadgen-linux_amd64），
		// 而候选目录本身就是那个 bin 目录；直接 os.Open(该字段) 依赖进程 CWD，脆。
		base := filepath.Base(strings.TrimPrefix(fields[1], "*"))
		if base == "" || base == "." || base == string(filepath.Separator) {
			return nil, fmt.Errorf("行 %q 的路径无法解析文件名", line)
		}
		hashes[base] = digest
	}
	if len(hashes) == 0 {
		return nil, errors.New("清单为空（没有任何产物条目）")
	}
	return hashes, nil
}

// fileSHA256 计算文件摘要（十六进制小写）。
func fileSHA256(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = file.Close() }()
	digest := sha256.New()
	if _, err := io.Copy(digest, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(digest.Sum(nil)), nil
}

// isNotExist 判断错误是否为「文件/目录不存在」（唯一按「无产物」处理的情形）。
func isNotExist(err error) bool {
	return errors.Is(err, os.ErrNotExist)
}
