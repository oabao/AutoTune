# PRD：前端真实登录（Frontend Real Login）

## 1. 项目信息

- **Language**：中文
- **技术栈**：后端 Go 1.22 + Gin + GORM/PostgreSQL；前端 React 18 + TypeScript + Vite + AntD（沿用现状，不引入新框架）
- **分支**：`feature/frontend-login`
- **原始需求复述**：把前端从「硬编码管理员身份（`X-User-ID: usr-demo-admin` / `X-User-Role: organization_admin`）」升级为「真实登录」——用户能登录、拿到凭证（token）、前端持久化并在请求中携带、后端真正校验凭证（而非信任 header）、前端路由级鉴权守卫（未登录跳登录页、无权限提示），并支持登出。

## 2. 现状盘点（代码事实，供架构师对齐）

1. **前端身份硬编码**：`web/src/api/client.ts` 第 41-43 行（`request()`）与 158-160 行（`uploadAdapterArtifact()`）硬编码 `X-User-ID: usr-demo-admin`、`X-User-Role: organization_admin`。
2. **后端「信任 header」而非真校验**：`internal/controlplane/middleware.go` 的 `RequireAuth` 只读 `X-User-ID`（非空即放行），`RequirePermission` 只读 `X-User-Role`（用 `rbac.HasPermission` 判断）。这两个 header 由前端伪造，等于没有真鉴权。
3. **真正路由在 `cmd/rsi-web/main.go`**：`internal/controlplane/router.go` 的 `SetupRouter` 是**未被 rsi-web 使用**的旧/测试用路由。`main.go` 内联注册全部 `/api/v1` 路由，**只有少量写端点挂了鉴权中间件**（`PUT /model-profiles/:role`、`POST /adapters`、`POST /adapters/upload`、`POST /adapters/:id/enable|disable`），**绝大多数 GET 端点与 `POST /optimization/tasks` 完全无鉴权**。
4. **User 无密码字段**：`internal/model/model.go` 的 `User{ID, Name(uniqueIndex), Email, CreatedAt}`，没有 password；`Membership{UserID, OrganizationID, Role}` 映射用户↔组织↔角色。
5. **无 token/session 模型、无登录端点、无 GetUserByName**：`store.Repository` 只有 `ListUsers`，没有按名取用户、密码比对、成员关系查询。
6. **`secret.go` 是「加密」不是「签名」**：`RSI_SECRET_KEY`（32 字节，hex/base64）用于 AES-256-GCM 加解密模型 `auth_token`，不提供 HMAC/签名能力。
7. **依赖现状**：`go.mod` **无 JWT 库**；`golang.org/x/crypto` 已是（间接）依赖，可直接用 `x/crypto/bcrypt` 做密码哈希，**无需新增依赖**。
8. **Worker 协议独立鉴权**：worker 控制协议用 `RSI_WORKER_TOKEN`，与本 PRD 无关，保持不变。
9. **前端现状**：无登录页、无 token 存储、无路由守卫；`AppLayout.tsx` 菜单是静态 `NAV_GROUPS`（无角色过滤）；header 显示「控制面 · MVP」Tag；`main.tsx` 用 `BrowserRouter`；状态管理用 React Query + React 本地状态（设计文档建议的 Zustand 未引入）。

## 3. 产品目标

**一句话**：用「用户名/密码登录 → 签发签名 token → 前端持久化并携带 → 后端校验 token → 路由守卫 + 登出」的最小闭环，替换掉前端的硬编码管理员身份，使平台具备真实、可验证、可审计的身份认证。

可衡量目标：

1. **登录闭环**：demo 管理员能用种子账号登录，前端所有请求改由 token 鉴权，硬编码 header 100% 移除。
2. **鉴权兜底**：无 token / 无效 token / 过期 token 访问受保护接口一律 401，伪造 `X-User-ID/X-User-Role` header 不再生效。
3. **前端体验**：未登录访问任意受保护路由自动跳登录页；登录后回到原目标页；登出后回到登录页且本地凭证被清除。

## 4. 用户故事

- **作为平台管理员**，我希望用账号密码登录平台，以便平台知道「我是谁」，并以我的真实角色（而非统一 demo 管理员）来授权和记录审计。
- **作为组织管理员**，我希望登录后仍能像以前一样访问全部功能（模型配置、插件启停、用户/组织管理），以便迁移后不丢失能力。
- **作为只读访客/审计员**，我希望登录后只能看到与我角色匹配的菜单与操作，越权操作被后端拒绝并提示「权限不足」，以便角色权限真正生效。
- **作为使用者**，我希望长时间不用或主动登出后，本地凭证失效、需重新登录，以便保护账号安全。

## 5. 认证方案结论（关键决策，供架构师直接采用）

### 5.1 Token 类型：HMAC-SHA256 签名、无状态、紧凑格式

- **结论**：自研紧凑签名 token，**不引入 JWT 库**（`go.mod` 当前无 JWT 依赖，避免新增第三方）。
- **格式**：`base64url(payload_json) "." base64url(HMAC-SHA256(payload_json))`，payload 为：

  ```json
  { "sub": "usr_xxx", "role": "organization_admin", "org": "org_xxx", "iat": 1699999999, "exp": 1700086399 }
  ```

  - `sub`：用户 ID；`role`：登录时解析出的角色；`org`：组织 ID（多租户 P2 预留，P0 用登录解析到的组织）。
- **签名密钥**：直接复用 `RSI_SECRET_KEY` 的 32 字节（经 `secret.KeyFromEnv()` 校验）；建议用域分离派生 `HMAC-SHA256(key, "rsi-login-token-v1")` 避免与 AES 密钥语义混淆（可选，非强制）。**未设置 `RSI_SECRET_KEY` 时**：启动时生成一次性随机密钥并打高亮告警（单进程内可用、重启失效，仅开发用），生产必须设置，与现有 `secret.go` 的「未设置即降级 + 告警」语义一致。
- **默认过期**：24h（`RSI_TOKEN_TTL` 可配）。过期由 token 内 `exp` 声明 + 服务端校验，无需落库（无状态）。

### 5.2 密码存储：bcrypt

- **结论**：`model.User` 新增 `PasswordHash string`（`json:"-"`，`x/crypto/bcrypt`，cost 默认 10）。**绝不明文存储**，登录用 `bcrypt.CompareHashAndPassword` 校验。
- `store.Repository` 新增 `GetUserByName(name)`、`GetUserByID(id)`、`ListMembershipsByUser(userID)`。

### 5.3 Demo 种子数据（幂等初始化）

- 首次启动（`repo != nil`）时幂等 seed：
  - 组织：`org_demo`（名称「演示组织」）；
  - 用户：`usr-demo-admin`（`name` 即登录用户名 `admin`，`email` 可空），密码哈希自 `RSI_DEMO_ADMIN_PASSWORD`（默认 `admin123`，启动时若用默认值需打告警）；
  - 成员关系：`usr-demo-admin` ↔ `org_demo` ↔ `organization_admin`。
- 幂等策略：按 `name`/ID 判存在则跳过（或 `clause.OnConflict DoNothing`）。
- 复用现有 `AdminService.CreateUser` 的扩展点（增加可选 password 入参），保证与现 `POST /users` 行为兼容。

### 5.4 「header 模拟 → token 校验」平滑过渡

1. **后端**：改造 `RequireAuth` 为「校验 `Authorization: Bearer <token>`」，校验通过后把 `user_id / user_role / user_org` 写入 Gin context；`RequirePermission` 改为**从 context 读角色**（不再读 `X-User-Role` header）。移除对 `X-User-ID/X-User-Role` 的信任。
2. **前端**：`client.ts` 删除两处硬编码 header；`request()` 统一从凭证存储读取 token 注入 `Authorization`。
3. **覆盖范围**：把 `RequireAuth` 挂到**所有 `/api/v1` 业务路由**（除 `POST /auth/login` 与 worker 协议），一次性补上「大部分 GET 端点无鉴权」的缺口。→ 这是本 PRD 相对现状最大的安全修复点。
4. **兼容窗口（可选，不建议默认开启）**：如需本地零感知迁移，可提供 `RSI_AUTH_LEGACY_HEADER=1` 环境变量在 dev 下临时放行 header，**默认关闭**，上线前移除。

> ⚠️ 关键实现风险（SSE）：前端 `subscribeTaskEvents()` 用 `EventSource`，**原生不支持自定义 header（无法带 Authorization）**。若对 SSE 端点 `GET /optimization/tasks/:id/events` 也强制鉴权，需二选一：① 改用 fetch + ReadableStream 实现 SSE（可带 header，推荐）；② token 走 query/`Cookie`。否则该端点需单独豁免。此项列入待确认问题。

## 6. 需求池（带验收标准）

### P0 —— 必须完成（核心登录闭环）

**P0-1 后端登录端点 `POST /api/v1/auth/login`**
- 入参 `{username, password}`；出参 `{token, expires_at, user:{id, name, role, org_id}}`。
- 验收：正确账号密码 → `200` + 有效 token + 角色信息；密码错误或用户不存在 → `401`（**统一错误文案**，防用户名枚举）；字段缺失/格式错误 → `400`；数据库不可用 → `503`。

**P0-2 token 签发与校验中间件（替换 header 信任）**
- 新增 token 签发（登录时）与校验（中间件）逻辑，签名用 `RSI_SECRET_KEY`。
- 验收：无 `Authorization` → `401`；token 签名无效 / `exp` 过期 / 被篡改 → `401`；有效 → 放行并把 `user_id/user_role/user_org` 写入 context；**手动伪造 `X-User-ID: usr-demo-admin` + `X-User-Role: organization_admin` 且不带 token 访问受保护接口 → 必须 401**（证明不再信任 header）。

**P0-3 密码哈希与用户查询**
- `model.User` 增 `PasswordHash`（`json:"-"`）；`CreateUser` 支持可选 password（bcrypt）。
- 验收：DB 中无明文密码；`GetUserByName` 可查询；登录比对走 bcrypt；已有无密码用户（历史数据）登录时返回明确「未设置密码」而非崩溃。

**P0-4 Demo 种子数据**
- 启动幂等 seed demo 组织 + `admin` 用户（`usr-demo-admin`，角色 `organization_admin`）+ 成员关系。
- 验收：全新库首次启动后能用 `admin` + 种子密码登录成功；重复启动不产生重复组织/用户/成员关系。

**P0-5 前端登录页 `web/src/pages/LoginPage.tsx`**
- 账号/密码输入、必填校验、加载态、错误提示（`401` 显示「用户名或密码错误」）、登录成功后跳转。
- 验收：空提交有校验提示；错误密码提示明确；成功后跳转到登录前目标页（或默认 `/`）。

**P0-6 前端凭证持久化 + 请求携带**
- 新增 `web/src/auth/`（token 存储 + `useAuth`/`AuthContext` 或等价 hook）；`client.ts` 删除硬编码 header，统一注入 `Authorization: Bearer <token>`。
- 验收：登录后刷新页面仍保持登录态；所有请求（含上传）自动携带 token；代码库中不再存在 `usr-demo-admin`/`organization_admin` 硬编码。

**P0-7 401 统一处理**
- `request()` 捕获 `401`：清除本地凭证 + 跳转 `/login`（保留回跳地址）。
- 验收：token 失效后任意请求触发自动登出并跳登录，不出现白屏/无限报错。

**P0-8 登出**
- 前端提供登出入口（布局右上角用户菜单「退出登录」）；登出清除凭证并跳登录。
- 验收：登出后受保护路由不可访问，需重新登录。

**P0-9 路由守卫（基础）**
- `RequireAuth` 路由包装组件：未登录访问受保护路由 → 重定向 `/login` 并记录 `from`。
- 验收：未登录直接访问 `/admin/users` 等路径 → 跳登录；登录后回到原路径。

### P1 —— 应该完成（权限细化与体验）

**P1-1 角色→前端菜单/按钮映射**
- 前端维护与 `internal/rbac` 对齐的「角色→权限点」映射；`AppLayout` 按角色过滤菜单，按钮级 `can(action)` 控制显隐/禁用。
- 验收：`viewer` 登录看不到管理/写操作入口；`auditor` 可见审计日志但不可见模型配置；越权直达 URL 被后端 403 拦截（前后端双保险）。

**P1-2 无权限提示（403 页/提示）**
- 前端对 `403` 展示「权限不足」提示/跳转兜底页；后端 `RequirePermission` 继续返回 `403`。
- 验收：低权限角色触发越权操作时得到明确反馈而非静默失败。

**P1-3 token 刷新 / 过期策略**
- 引入刷新机制（短期 access + 长期 refresh，或滑动过期）；`RSI_TOKEN_TTL` 可配。
- 验收：access 过期后无感续期或引导重新登录；token 过期不导致数据请求静默失败。

**P1-4 「记住我」**
- 登录页勾选「记住我」→ token 存 `localStorage`（跨会话）；不勾选 → `sessionStorage`（关闭浏览器即失效）。
- 验收：勾选后关浏览器重开仍登录；不勾选则关闭浏览器后需重登。

**P1-5 登出服务端化（可选）**
- `POST /auth/logout` + 简单撤销（内存黑名单或 token 版本号），配合刷新机制实现真失效。

### P2 —— 可选增强

- **P2-1 OIDC/OAuth2 登录**：对接设计文档 §14.1 建议的 OIDC/OAuth2（企业 SSO/LDAP），作为密码登录之外的第二登录方式。
- **P2-2 手机号登录**：短信验证码登录（需短信通道）。
- **P2-3 多租户切换**：用户属于多组织（`Membership` 已支持），登录后可在「所属组织 + 对应角色」间切换，`org` 上下文随 token 或会话切换。

## 7. UI 相关

### 7.1 登录页设计

- 居中卡片式登录（暗色主题对齐现有 `theme.ts` 的 `darkAlgorithm`）：平台 Logo +「RSI Platform」标题、用户名输入、密码输入（可切换明文）、「记住我」复选框（P1）、「登录」主按钮、错误提示区、loading 态。
- 登录页独立于 `AppLayout`（无侧边栏），路由 `/login`；已登录访问 `/login` 重定向 `/`。

### 7.2 路由守卫

- `App.tsx` 拆两层：`/login` 公共路由 + 受保护路由（包在 `RequireAuth` 内 + `AppLayout`）。
- 守卫读取凭证：无 token → `<Navigate to="/login" state={{from: location}} replace />`；登录成功读取 `from` 回跳。
- 角色维度（P1）：`RequireRole`/`can(action)` 包装，命中不到权限时渲染 403 兜底页。

### 7.3 布局改造

- `AppLayout` 右上角替换静态「控制面 · MVP」Tag 为「当前用户名 + 角色 + 组织」与「退出登录」下拉；新建任务按钮按 `can(create_task)` 显隐。

## 8. 待确认问题

1. **SSE 鉴权方式**：`EventSource` 无法带 `Authorization` header。是否接受「改用 fetch + ReadableStream 实现 SSE」？还是 SSE 端点暂时豁免鉴权（仅靠其内部 task 上下文）？
2. **多组织下的角色解析**：用户可能有多条 `Membership`（多组织、多角色）。P0 登录返回的 `role/org` 取哪一条（默认组织？最高权限？第一条）？是否需要为 `Membership` 增加 `primary` 标记？
3. **历史/存量用户无密码**：现有 DB 里由 `POST /users` 创建的用户均无密码。登录时这类用户如何处理（禁止登录、首次登录强制设密码、管理员重置）？
4. **`RSI_SECRET_KEY` 未设置的部署约束**：是否允许「未设置密钥时用一次性内存密钥仅跑 dev」？生产是否强制要求设置并作为启动前置校验？
5. **鉴权覆盖范围**：是否确认「所有 `/api/v1` 业务端点（含只读 GET）统一挂 `RequireAuth`」？只读数据（如 `/config`、`/programs`）是否需要对外匿名可见？
