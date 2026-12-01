# 前端真实登录 — 增量架构设计与任务分解

> 架构师：高见远（Gao）｜分支 `feature/frontend-login`｜输入 PRD：`docs/prd/frontend-login-prd.md`
> 本文为**增量设计**：在不破坏 worker 协议鉴权、不新增第三方依赖的前提下，把「硬编码 X-User-ID/X-User-Role」升级为「真实登录 → 签名 token → 前后端校验」的闭环。

---

# Part A — 系统设计

## 1. 实现方案与框架选型

### 1.1 核心难点与选型结论

| 难点 | 选型结论 | 依据 |
|------|----------|------|
| Token 防篡改 + 无状态 | 自研 **HMAC-SHA256 紧凑签名 token**，不引 JWT 库 | `go.mod` 无 JWT 依赖，遵守「零新增第三方」铁律 |
| 密码存储 | `golang.org/x/crypto/bcrypt`（cost 10） | `x/crypto` 已是现有（间接）依赖，零新增 |
| 密钥复用 | 复用 `secret.KeyFromEnv()` 的 32 字节，再 **域分离派生** `HMAC-SHA256(key, "rsi-login-token-v1")` | 避免与 AES-256-GCM 加密密钥语义混淆 |
| 鉴权中间件 | 改造 `RequireAuth` 校验 `Authorization: Bearer` 并写 context；`RequirePermission` 从 context 读角色 | 移除对伪造 header 的信任 |
| 路由挂载 | 把业务路由整体迁到 `r.Group("/api/v1", RequireAuth(signer))` 组 | 避免 group 级中间件误伤 worker 协议（worker 已有独立 `X-Worker-Token`） |
| SSE 鉴权 | **fetch + ReadableStream**（可带 Authorization） | `EventSource` 原生不能带自定义 header，见 §5 决策 |

### 1.2 Token 方案（`internal/auth`）

- **格式**：`base64url(payload_json) "." base64url(HMAC-SHA256(derivedKey, payload_json))`
- **payload**：`{"sub":"usr_xxx","role":"organization_admin","org":"org_xxx","iat":1699999999,"exp":1700086399}`
- **签名密钥**：`derivedKey = HMAC-SHA256(RSI_SECRET_KEY(32B), "rsi-login-token-v1")`；未设置 `RSI_SECRET_KEY` 时生成一次性 32 字节随机密钥并打高亮告警（单进程内可用、重启失效）。
- **TTL**：默认 24h，`RSI_TOKEN_TTL`（Go duration 字符串）可配。
- **校验**：拆两段 → 重算 HMAC → `hmac.Equal` 常量时间比较 → 校验 `exp`。

### 1.3 架构模式

- **后端**：延续现有「Handler/Service/Repository」分层，新增 `internal/auth`（纯函数签名能力）+ `controlplane.AuthService`（登录编排）。
- **前端**：延续 React 本地状态 + React Query，新增 `web/src/auth/`（`AuthContext` + `RequireAuth` 守卫），不引入 Zustand（保持现状）。

### 1.4 关键实现要点（防踩坑）

1. **真正路由在 `cmd/rsi-web/main.go`**：所有鉴权改动只改这里与 `internal/controlplane`。`internal/controlplane/router.go` 的 `SetupRouter` 仍被 `cmd/rsi-server/main.go` 使用，**不能改错成只改 router.go**；因 `RequireAuth` 签名变化，router.go / rsi-server / handler_test 需同步做**签名兼容**改造。
2. **Worker 协议不受影响**：`controlplane.NewWorkerHandler(...).Register(public)` 仍挂到**公开组**（其内部用 `X-Worker-Token` 自鉴权）；业务路由挂到**鉴权组**，两组路径无冲突。
3. **SSE 后端端点不变**（`GET /optimization/tasks/:id/events`），仅从公开组移到鉴权组；**鉴权方式由前端改用 fetch 携带 Authorization**，后端零改动。

---

## 2. 文件列表

### 2.1 后端新增

| 相对路径 | 说明 |
|----------|------|
| `internal/auth/token.go` | token 签发/校验（`Claims`、`Signer`、`Issue`、`Verify`、域分离派生） |
| `internal/auth/token_test.go` | token 单测（签发/篡改/过期/密钥派生） |
| `internal/controlplane/auth.go` | `AuthService` + `LoginHandler` + 登录 DTO + 错误映射 |
| `internal/controlplane/auth_test.go` | 登录集成测试（正确/错误密码/无密码用户/DB 不可用） |
| `internal/controlplane/seed.go` | `SeedDemoAdmin`（幂等 seed org_demo + admin + membership） |
| `internal/controlplane/seed_test.go` | seed 幂等测试 |
| `internal/controlplane/login_e2e_test.go` | 登录→token→访问受保护接口→伪造 header 401 的端到端测试 |

### 2.2 后端修改

| 相对路径 | 说明 |
|----------|------|
| `internal/model/model.go` | `User` 增 `PasswordHash string`（`json:"-"`） |
| `internal/store/repository.go` | 增 `GetUserByName` / `GetUserByID` / `ListMembershipsByUser` |
| `internal/controlplane/admin.go` | `CreateUser` 拆出 `CreateUserWithPassword`（可选 password，bcrypt） |
| `internal/controlplane/middleware.go` | `RequireAuth(signer)` 校验 Bearer 写 context；`RequirePermission` 读 context |
| `internal/controlplane/middleware_test.go` | 按新签名重写（token 鉴权，header 不再生效） |
| `internal/controlplane/router.go` | `SetupRouter` 增 `signer *auth.Signer` 入参（兼容旧二进制） |
| `cmd/rsi-server/main.go` | 构造 signer 传给 `SetupRouter` |
| `internal/controlplane/handler_test.go` | 测试构造 signer 传给 `SetupRouter` |
| `cmd/rsi-web/main.go` | 构造 signer、seed、公开组(login+worker)/鉴权组拆分、全量业务路由挂鉴权 |

### 2.3 前端新增

| 相对路径 | 说明 |
|----------|------|
| `web/src/auth/auth.ts` | token/user 的 `localStorage` 存取（`loadAuth/saveAuth/clearAuth/getToken`） |
| `web/src/auth/AuthContext.tsx` | `AuthProvider` + `useAuth`（`login/logout/user`，注册 401 全局处理） |
| `web/src/auth/RequireAuth.tsx` | 路由守卫（未登录 `Navigate → /login` 记录 `from`） |
| `web/src/pages/LoginPage.tsx` | 登录页（表单校验/loading/错误提示/回跳） |
| `web/src/pages/ForbiddenPage.tsx` | 403 兜底页 |

### 2.4 前端修改

| 相对路径 | 说明 |
|----------|------|
| `web/src/api/types.ts` | 增 `LoginRequest` / `LoginResponse` / `AuthUser` |
| `web/src/api/client.ts` | 删除硬编码 header、注入 `Authorization`、`login()`、401 全局处理、SSE 改 fetch+ReadableStream |
| `web/src/main.tsx` | `BrowserRouter` 内包 `AuthProvider` |
| `web/src/App.tsx` | 拆 `/login` 公共路由 + 受保护路由（`RequireAuth` + `AppLayout`） |
| `web/src/layout/AppLayout.tsx` | 右上角「用户名+角色+组织」+ 退出登录；按角色过滤菜单 |

---

## 3. 数据结构与接口

```mermaid
classDiagram
    class Claims {
        +string Sub   // 用户 ID
        +string Role  // 登录解析角色
        +string Org   // 组织 ID
        +int64 Iat
        +int64 Exp
    }

    class Signer {
        -[]byte key          // 域分离后的 HMAC 密钥
        -time.Duration ttl
        +NewSigner(key []byte, ttl time.Duration) *Signer
        +SignerFromEnv(ttl time.Duration) *Signer
        +Issue(sub string, role string, org string) (string, time.Time, error)
        +Verify(token string) (*Claims, error)
    }

    class LoginRequest {
        +string Username
        +string Password
    }
    class LoginUser {
        +string ID
        +string Name
        +string Role
        +string OrgID
    }
    class LoginResponse {
        +string Token
        +time.Time ExpiresAt
        +LoginUser User
    }

    class AuthService {
        -repo *store.Repository
        -signer *auth.Signer
        +NewAuthService(repo *store.Repository, signer *auth.Signer) *AuthService
        +Login(username string, password string) (*LoginResponse, error)
    }

    class User {
        +string ID
        +string Name   // uniqueIndex
        +string Email
        +string PasswordHash   // json:"-"
        +time.Time CreatedAt
    }

    class Membership {
        +string ID
        +string UserID
        +string OrganizationID
        +string Role
        +time.Time CreatedAt
    }

    class Repository {
        +GetUserByName(name string) (*model.User, error)
        +GetUserByID(id string) (*model.User, error)
        +ListMembershipsByUser(userID string) ([]model.Membership, error)
    }

    class RequireAuth {
        +RequireAuth(signer *auth.Signer) gin.HandlerFunc
    }
    class RequirePermission {
        +RequirePermission(action string) gin.HandlerFunc
    }

    AuthService --> Repository : 查询用户/成员关系
    AuthService --> Signer : 签发 token
    AuthService --> LoginResponse : 返回
    LoginResponse --> LoginUser
    Signer --> Claims : 编解码
    User "1" --> "*" Membership : 拥有
    RequireAuth --> Signer : 校验并写 context
    RequirePermission ..> RequireAuth : 读取 context 角色
```

**接口签名补充（Go）**

```go
// internal/auth/token.go
type Claims struct {
    Sub  string `json:"sub"`
    Role string `json:"role"`
    Org  string `json:"org"`
    Iat  int64  `json:"iat"`
    Exp  int64  `json:"exp"`
}
func NewSigner(key []byte, ttl time.Duration) (*Signer, error) // key 必须 32 字节
func SignerFromEnv(ttl time.Duration) *Signer                    // 读 secret.KeyFromEnv；nil 时随机 + 告警
func (s *Signer) Issue(sub, role, org string) (string, time.Time, error)
func (s *Signer) Verify(token string) (*Claims, error)          // ErrInvalidToken / ErrExpiredToken

// internal/controlplane/middleware.go
func RequireAuth(signer *auth.Signer) gin.HandlerFunc
func RequirePermission(action string) gin.HandlerFunc

// internal/controlplane/auth.go
var ErrInvalidCredentials = errors.New("invalid credentials")
type LoginRequest struct {
    Username string `json:"username"`
    Password string `json:"password"`
}
type LoginResponse struct {
    Token     string    `json:"token"`
    ExpiresAt time.Time `json:"expires_at"`
    User      LoginUser `json:"user"`
}
type LoginUser struct {
    ID    string `json:"id"`
    Name  string `json:"name"`
    Role  string `json:"role"`
    OrgID string `json:"org_id"`
}
func NewAuthService(repo *store.Repository, signer *auth.Signer) *AuthService
func (s *AuthService) Login(username, password string) (*LoginResponse, error)
func LoginHandler(svc *AuthService) gin.HandlerFunc

// internal/controlplane/seed.go
func SeedDemoAdmin(repo *store.Repository) error
```

**前端接口（TS）**

```ts
// web/src/api/types.ts
export interface LoginRequest { username: string; password: string }
export interface AuthUser { id: string; name: string; role: string; org_id: string }
export interface LoginResponse { token: string; expires_at: string; user: AuthUser }

// web/src/auth/auth.ts
export function loadAuth(): { token: string; user: AuthUser } | null
export function saveAuth(state: { token: string; user: AuthUser }): void
export function clearAuth(): void
export function getToken(): string | null

// web/src/auth/AuthContext.tsx
export function AuthProvider(props: { children: ReactNode }): JSX.Element
export function useAuth(): { user: AuthUser | null; login: (u: string, p: string) => Promise<void>; logout: () => void }

// web/src/api/client.ts
export function setUnauthorizedHandler(fn: () => void): void
export function subscribeTaskEvents(taskId, onEvent, onError?): () => void  // fetch + ReadableStream 版
```

---

## 4. 程序调用流程

### 4.1 登录 → 签发 → 存储 → 请求鉴权 → 401 主链路

```mermaid
sequenceDiagram
    participant U as 浏览器
    participant FE as React 前端
    participant API as Gin /api/v1
    participant AS as AuthService
    participant R as Repository(DB)
    participant SG as auth.Signer

    Note over FE,API: ① 登录
    U->>FE: 提交账号密码
    FE->>API: POST /auth/login {username,password}
    API->>AS: Login(username,password)
    AS->>R: GetUserByName(username)
    alt 用户不存在或 PasswordHash 为空
        R-->>AS: ErrNotFound / 无密码
        AS-->>API: ErrInvalidCredentials
        API-->>FE: 401 {"error":"用户名或密码错误"}
    else 用户存在
        R-->>AS: User{PasswordHash}
        AS->>AS: bcrypt.CompareHashAndPassword
        alt 密码不匹配
            AS-->>API: ErrInvalidCredentials
            API-->>FE: 401 {"error":"用户名或密码错误"}
        else 密码正确
            AS->>R: ListMembershipsByUser(user.ID)
            R-->>AS: [Membership] → 解析 role/org
            AS->>SG: Issue(sub,role,org)
            SG-->>AS: token + expires_at
            AS-->>API: LoginResponse
            API-->>FE: 200 {token,expires_at,user}
            FE->>FE: saveAuth({token,user}) → localStorage
            FE->>FE: 跳转 from 或 /
        end
    end

    Note over FE,API: ② 受保护请求
    FE->>API: GET /programs (Authorization: Bearer <token>)
    API->>API: RequireAuth: Verify(token) → c.Set(user_id/role/org)
    API-->>FE: 200 数据

    Note over FE,API: ③ 401 兜底
    FE->>API: 任意请求（token 过期/被篡改）
    API->>API: Verify 失败 → 401
    API-->>FE: 401
    FE->>FE: clearAuth() + 跳转 /login?from=...
```

### 4.2 SSE 鉴权链路（fetch + ReadableStream）

```mermaid
sequenceDiagram
    participant FE as React 前端
    participant API as Gin /api/v1
    participant R as Runner

    FE->>FE: 取 token = getToken()
    FE->>API: fetch(GET /optimization/tasks/:id/events, {headers:{Authorization: Bearer}})
    API->>API: RequireAuth: Verify(token) 通过
    API->>R: Subscribe(id)
    R-->>API: hist + ch + cancel
    API-->>FE: 200 text/event-stream
    loop 事件帧
        R->>API: AgentEvent
        API-->>FE: "data: {...}\n\n" / ": ping\n\n"
        FE->>FE: ReadableStream.getReader() 读字节 → 缓冲按 \n\n 切帧 → 解析 "data:" → onEvent
    end
    FE->>API: 组件卸载 → AbortController.abort()
    API->>R: cancel()
```

---

## 5. 待明确事项与假设（对应 PRD §8 五问决策）

| # | PRD 问题 | 决策 |
|---|----------|------|
| 1 | SSE 鉴权方式 | **采用 fetch + ReadableStream**。`EventSource` 无法带 `Authorization`；query token 会泄漏到日志/Referer、且需额外一次性 token 机制。fetch 方案后端 SSE 端点零改动，仅前端替换实现（自写 SSE 帧解析，忽略 `: ping` 注释帧）。 |
| 2 | 多组织 role/org 解析 | P0 **确定性取一条**：优先 `organization_admin`，其次按 `created_at` 最早；无成员关系则拒绝登录。demo admin 仅一条，无歧义；多组织切换留 P2-3。 |
| 3 | 存量无密码用户 | **不能登录**：返回与「密码错误」一致的 401「用户名或密码错误」（防枚举），服务端日志记录「未设置密码」。`POST /users` 增可选 `password`（bcrypt），后续可创建可登录用户。 |
| 4 | 未设 `RSI_SECRET_KEY` | **dev 允许**：启动生成一次性随机密钥 + 高亮告警（重启失效）；`RSI_ENV=production` 时启动即 `log.Fatal`（生产强制）。与 `secret.go`「未设置即降级+告警」语义一致。 |
| 5 | 全路由挂鉴权 | **是**：所有 `/api/v1` 业务端点（含只读 GET：`/config`、`/programs`、`/workers`、`/quotas`、`/artifacts`、`/knowledge`、`/audit-logs`、`/roles` 等）统一 `RequireAuth`。仅 `POST /auth/login` 与 worker 协议豁免；**不对外匿名**。 |

---

# Part B — 任务分解

## 6. Required Packages

**零新增第三方依赖**（铁律）。沿用现有：

```
- golang.org/x/crypto       （bcrypt，已是现有依赖，直接使用）
- github.com/gin-gonic/gin  （已有）
- gorm.io/gorm / gorm.io/driver/postgres  （已有）
- react@18 / react-router-dom / antd / @tanstack/react-query / vite / typescript  （已有，前端零新增）
```

---

## 7. 任务列表（有序，依赖为单向链 + 仅依赖 T01）

### T01 — 后端认证底座：token 包 + 数据层 + 中间件改造（基础设施）

- **Source Files**：
  - `internal/auth/token.go`（新增）
  - `internal/auth/token_test.go`（新增）
  - `internal/model/model.go`（改：User.PasswordHash）
  - `internal/store/repository.go`（改：GetUserByName/GetUserByID/ListMembershipsByUser）
  - `internal/controlplane/admin.go`（改：CreateUserWithPassword）
  - `internal/controlplane/middleware.go`（改：RequireAuth(signer) + RequirePermission 读 context）
  - `internal/controlplane/middleware_test.go`（重写）
- **Dependencies**：无
- **Priority**：P0
- **验收**：`auth.Signer` 签发/校验通过；篡改/过期 token 校验失败；`RequireAuth` 不再信任 X-User-ID header（不带 token 伪造 header → 401）；本包与 controlplane 单测通过。

### T02 — 登录端点 + Demo seed + 路由鉴权挂载 + 旧路由兼容

- **Source Files**：
  - `internal/controlplane/auth.go`（新增：AuthService/LoginHandler/DTO）
  - `internal/controlplane/auth_test.go`（新增）
  - `internal/controlplane/seed.go`（新增：SeedDemoAdmin）
  - `cmd/rsi-web/main.go`（改：signer 初始化 + seed + 公开组/鉴权组拆分 + 全业务路由挂鉴权）
  - `internal/controlplane/router.go`（改：SetupRouter 增 signer 入参）
  - `cmd/rsi-server/main.go`（改：传 signer）
  - `internal/controlplane/handler_test.go`（改：传测试 signer）
- **Dependencies**：T01
- **Priority**：P0
- **验收**：`POST /auth/login` 正确账号→200+token；错误/无密码→401；字段缺失→400；DB 不可用→503。`curl` 不带 token 访问 `GET /programs` → 401；带 token → 200；worker 协议 `X-Worker-Token` 流程不回归；rsi-web 与 rsi-server 均编译通过。

### T03 — 前端认证状态层 + API 客户端改造（含 SSE fetch + 401 处理）

- **Source Files**：
  - `web/src/api/types.ts`（改：LoginRequest/LoginResponse/AuthUser）
  - `web/src/auth/auth.ts`（新增）
  - `web/src/auth/AuthContext.tsx`（新增）
  - `web/src/auth/RequireAuth.tsx`（新增）
  - `web/src/api/client.ts`（改：删硬编码 header + 注入 Authorization + login() + 401 全局处理 + SSE 改 fetch/ReadableStream）
  - `web/src/main.tsx`（改：包 AuthProvider）
- **Dependencies**：T01（契约确定，可与 T02 并行；端到端联调依赖 T02）
- **Priority**：P0
- **验收**：代码库中 `usr-demo-admin`/`organization_admin` 硬编码 100% 移除；所有请求（含上传、SSE）自动携带 `Authorization: Bearer`；401 触发清凭证 + 跳 `/login`。

### T04 — 登录页 + 路由守卫接入 + 布局登出/角色展示

- **Source Files**：
  - `web/src/pages/LoginPage.tsx`（新增）
  - `web/src/pages/ForbiddenPage.tsx`（新增）
  - `web/src/App.tsx`（改：/login 公共路由 + 受保护路由）
  - `web/src/layout/AppLayout.tsx`（改：用户名/角色/组织 + 退出登录 + 菜单角色过滤）
- **Dependencies**：T03
- **Priority**：P0
- **验收**：未登录访问 `/admin/users` 跳登录、登录后回跳；登出清除凭证并回登录页；`viewer` 登录看不到管理/写操作入口。

### T05 — 集成联调 + 端到端验收 + 回归

- **Source Files**：
  - `internal/controlplane/seed_test.go`（新增：seed 幂等）
  - `internal/controlplane/login_e2e_test.go`（新增：登录→token→受保护接口→伪造 header 401）
  - `docs/design/frontend-login-design.md`（本文档，作为验收依据）
  - `docs/TASKS.md` / `docs/DECISIONS.md`（变更记录，如有）
- **Dependencies**：T02、T04
- **Priority**：P0
- **验收**：`admin` + `admin123`（或 `RSI_DEMO_ADMIN_PASSWORD`）全流程登录；6 程序/优化任务功能不回归；重复启动不重复 seed；SSE 事件流在鉴权下正常推送；`CGO_ENABLED=0` 构建通过。

---

## 8. Shared Knowledge（交叉关注点，供 Engineer 遵循）

- **统一错误格式**：沿用现状 `{"error":"..."}`（非 `{code,data,message}`）。
- **Token**：`base64url(payload).base64url(hmac)`，`Authorization: Bearer <token>`；签名密钥 = `HMAC-SHA256(RSI_SECRET_KEY(32B), "rsi-login-token-v1")`；TTL 默认 24h（`RSI_TOKEN_TTL`）。
- **登录错误防枚举**：用户不存在 / 密码错误 / 未设置密码 **统一返回 401「用户名或密码错误」**；差异仅写服务端日志。
- **前端凭证**：`localStorage` 键 `rsi.auth`，存 `{token, user}`（user 来自登录响应，不做前端 token 解码）；登出/401 时清除。
- **401 全局处理**：`client.ts` 暴露 `setUnauthorizedHandler`，`AuthProvider` 注册（清凭证 + 跳 `/login?from=`）；登录请求本身不触发跳转（避免死循环）。
- **SSE 帧解析**：按 `\n\n` 切帧，取以 `data:` 开头的行拼接后 `JSON.parse`；忽略 `: ping` 注释帧与无法解析帧。
- **审计**：`Audit` 中间件读 context `user_id`（现来自 token），`RequireAuth` 必须在 `Audit` 之前挂载。
- **时间**：token `iat/exp` 用 Unix 秒（UTC）；前端 `expires_at` 为 RFC3339。
- **构建**：`export PATH="$HOME/rsi-toolchain/go/bin:$PATH" GOTOOLCHAIN=local CGO_ENABLED=0 GOPROXY=https://goproxy.cn,direct`。

---

## 9. 任务依赖图

```mermaid
graph TD
    T01[T01 后端认证底座] --> T02[T02 登录端点+seed+路由挂载]
    T01 --> T03[T03 前端认证状态层+client改造]
    T03 --> T04[T04 登录页+守卫+布局]
    T02 --> T05[T05 集成联调+E2E验收]
    T04 --> T05
```
