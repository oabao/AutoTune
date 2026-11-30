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
