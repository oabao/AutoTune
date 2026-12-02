# 工程规范（P0-03）

> 全项目统一遵守，plan.md P0-03 要求。

## 1. 代码格式

- Go 代码统一 `gofmt` + `goimports`。
- 命名：包名小写无下划线；导出标识符驼峰；错误变量 `err`。
- 每个导出的类型/函数必须有文档注释（godoc 风格）。

## 2. 测试规范

- 测试框架：Go 标准库 `testing`。
- 每个功能必须有单元测试；模块间接口有 Contract Test；核心流程有集成测试。
- 采用表驱动测试（table-driven tests）。
- 测试命名：`TestXxx`，同目录 `xxx_test.go`。
- 运行：`go test ./...`，验收必须全绿。

## 3. API 版本

- 统一前缀 `/api/v1/`。
- 不兼容变更升级主版本 `/api/v2/`。
- 请求/响应 JSON，错误统一 `{"error": "...", "code": "..."}`。

## 4. 数据库迁移

- 迁移文件放 `migrations/`，命名 `0001_create_xxx.sql`（递增序号）。
- 每次 schema 变更新增迁移，不修改已应用的历史迁移。
- 用 GORM AutoMigrate 或显式 SQL 迁移，二选一（P1 决策）。

## 5. 日志规范

- 使用结构化日志（`log/slog`）。
- 字段：level、ts、msg、以及业务关联 id（organization_id/project_id/task_id/candidate_id/experiment_id/trace_id）。

## 6. 错误码规范

- 统一错误码枚举（P1 落地 `internal/controlplane/errcode`）。
- HTTP 状态 + 业务错误码分离。

## 7. 配置管理

- 环境变量优先，支持配置文件（YAML）。
- 敏感信息（数据库密码等）走环境变量/Secret，不写入代码或仓库。

## 8. Git 规范

- 分支：`main` + 功能分支 `feat/xxx`、修复 `fix/xxx`。
- 提交信息：`type(scope): 描述`（feat/fix/docs/test/refactor）。
- 提交前 `gofmt` + `go vet` + `go test ./...` 全过。

## 9. CI 基础流水线

- Makefile 提供 `make build` / `make test` / `make vet`。
- CI（GitHub Actions 或等价）：代码检查 + 构建 + 测试。

## 10. Docker 环境层的路径与工具链约定

> 代码落地：`internal/adapter/pathmap.go`（`EnvPath` / `MustEnvPath` / `NeedsContainerPaths`）、
> `internal/adapter/envtool.go`（`HostToolchainRequired`）、`internal/adapter/executor_docker.go`。

**路径必须相对 work_dir。** 容器里只挂载了宿主的 `WorkDir`（`-v <hostWorkDir>:<containerWorkDir>`,
`-w <containerWorkDir>`），宿主绝对路径在容器内不存在，拼进命令只会得到 `sh: <path>: not found`（exit 127）。
因此 `ExecRequest.Command` 里的可执行文件、脚本、产物目录一律相对 work_dir 表达（`./target/release/app`），
适配器通过 `adapter.EnvPath` / `adapter.MustEnvPath` 统一转换。用户手写的
`BuildSpec.BuildCommand` / `ValidationCmd` / `checks[].command` 同样受此约束；
无法表达为相对路径时 `MustEnvPath` 直接报错（给出「改用相对路径或补 Mounts」的修法），不做静默回退。

**构建环境与运行环境必须同平台 / 同 libc。** 产物是在容器内构建、再被运行容器执行的：
glibc 镜像里构建的二进制拿到 alpine（musl）里会 `not found`，跨架构（arm64/amd64）会 `exec format error`。
排查口诀：`not found` 先看 libc/解释器，`exec format error` 先看架构与 ELF 解释器路径。

**宿主覆盖项在容器内不生效。** `RSI_CARGO_BIN` / `RSI_DOTNET_BIN` / `RSI_NODE_BIN` 这类
「指定宿主可执行文件」的环境变量，在 docker/remote 下会被忽略：适配器改为传裸命令名
（`cargo` / `dotnet` / `node`），由镜像内的 PATH 解析。宿主有没有装工具链与容器内能否执行无关。
（当前已落地的适配器：Rust、C#/.NET、JavaScript；新增语言适配器请沿用同一判定。）

**工具链门禁按环境判定，而不是按宿主。** 编译/运行环境都是 docker（或 remote）时，
`ValidateEnvironment` 不再因宿主缺 `cargo` / `dotnet` 而失败（`HostToolchainRequired` 返回 false）；
宿主探测结果降级为构建日志里的一行提示（`[rsi] ...`）。本机模式（env 为 nil/local）门禁行为不变。

**serve 模式暂不支持 docker。** `Start()`（长驻服务）需要端口映射、健康探活与容器生命周期管理，
执行层尚未覆盖；运行时环境为 docker 时会显式拒绝并提示改用 once/bench，或把 runtime 环境设为 local。
刻意不实现「静默在宿主起服务」——那会产出一份与被测环境无关、却看起来成功的假数据。
