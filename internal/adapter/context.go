package adapter

// Context 是 Adapter 调用的结构化输入（D03 §3.3 原则一：接口输入必须是结构化数据）。
type Context struct {
	// ProgramID 是目标程序在 RSI 中的唯一标识。
	ProgramID string `json:"program_id,omitempty"`
	// ProgramVersion 是目标程序版本。
	ProgramVersion string `json:"program_version,omitempty"`
	// WorkDir 是目标程序的工作目录。
	WorkDir string `json:"work_dir,omitempty"`
	// Environment 是执行环境变量。
	Environment map[string]string `json:"environment,omitempty"`
	// Configuration 是当前配置。
	Configuration map[string]interface{} `json:"configuration,omitempty"`
	// Build 是构建/测试/验证/部署契约（D03 §3.3 + D06 §4.6，可选）。
	// 用户为复杂开源项目声明「怎么编译、怎么测试、怎么验证、怎么部署」；
	// 为 nil 时 Adapter 使用内置默认（如 demo 的 g++/javac 单文件编译）。
	Build *BuildSpec `json:"build,omitempty"`
}

// CorrectnessChecks 返回契约中的正确性检查项（无则返回空切片）。
// 供 Adapter 判断「是否使用多检查项契约门禁」。
func (c *Context) CorrectnessChecks() []CorrectnessCheck {
	if c == nil || c.Build == nil {
		return nil
	}
	return c.Build.Checks
}

// BuildSpec 是构建/测试/验证/部署契约（D03 §3.3 BuildRequest/TestRequest + D06 §4.6 Correctness Contract）。
//
// 针对需要修改源码的「复杂开源项目」（如 StarRocks/Pulsar），用户通过此契约声明：
//   - 构建方式（build_system + build_command）
//   - 测试方式（test_command）
//   - 正确性验证方式（validation_command）
//   - 部署方式（deploy_type + deploy_spec）
type BuildSpec struct {
	SourceDir      string `json:"source_dir,omitempty"`           // 源码目录（相对 WorkDir 或绝对路径）
	BuildSystem    string `json:"build_system,omitempty"`         // cmake / maven / make / g++ / javac / custom
	BuildCommand   string `json:"build_command,omitempty"`        // 构建命令（shell，如 "cmake -B build && cmake --build build -j"）
	TestCommand    string `json:"test_command,omitempty"`         // 测试命令（shell，如 "ctest --test-dir build" / "mvn test"）
	ValidationCmd  string `json:"validation_command,omitempty"`   // 正确性验证命令（shell）
	StaticCheckCmd string `json:"static_check_command,omitempty"` // 静态检查命令（shell，如 "go vet ./..." / "clang-tidy"，D03 §6.2 Step 5）
	DeployType     string `json:"deploy_type,omitempty"`          // docker / binary / cluster
	DeploySpec     string `json:"deploy_spec,omitempty"`          // 部署配置（JSON，如 docker-compose）
	// Checks 是正确的多检查项契约（D06 §4.6）：每项含类型/命令/成功条件/强制门禁/失败策略。
	Checks []CorrectnessCheck `json:"checks,omitempty"`
}
