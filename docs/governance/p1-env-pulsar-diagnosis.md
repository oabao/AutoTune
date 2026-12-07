# P1-env：Pulsar E2E 环境诊断与处置

> 状态：**已修复**（2026-12-08，经 codex 复核后实施）
> 用途：解释 `go test ./tests` 全量必红的根因，并给出可重复的环境口径
> 上游：`docs/development/global-development-plan.md` P1-env；`docs/governance/p1-pre-batch-inventory.md`

---

## 0. 结论先说

两层问题：

**第一层（表面）**：`TestP6PulsarEndToEnd` 失败不是代码缺陷，也不是订阅残留，而是
**Pulsar 4.0.2 standalone 在本环境消费 1000 条时 broker 分发器僵死**（999 正常、1000/1001 都是 0 条）。

**第二层（更严重，codex 审出）**：这个正确性检查本身有**假阳性**——
消息内容固定、主题固定、只统计条数不看内容，所以**只要主题里有历史消息，
即使本次生产完全失败也会「通过」**。

**已修复两层**：换唯一主题 + 加唯一 token 校验身份 + 批量降到 500（避开僵死边界）+ 检查后删主题。

## 1. 失败形态（实测）

```
$ CGO_ENABLED=0 go test ./tests -run '^TestP6PulsarEndToEnd$' -v
=== RUN   TestP6PulsarEndToEnd
警告：删除 Pulsar 测试订阅 rsi-sub-… 失败：exit status 1
    p6_pulsar_e2e_test.go:72: 基线正确性应通过
--- FAIL: TestP6PulsarEndToEnd (309.56s)
```

耗时稳定在 **~310 秒** = `dockerTimeout(300s)` + 开销。
说明消费命令**永不返回**，被超时兜底杀掉。

broker 侧对应日志（每次都是这一行）：

```
PersistentDispatcherSingleActiveConsumer - … / rsi-sub-… 
    Dispatcher is stuck and unblocking by issuing reads
```

主题统计显示：`msgIn=1000, msgOut=0, consumers=1` —— 生产成功、消费 0 条。

---

## 2. 根因定位（逐步排除）

### 2.1 不是订阅泄漏（PR #189 已修，且清空后仍失败）

先清空 11 个残留订阅 → 重跑 → **仍 310 秒失败**。
⇒ 泄漏会让情况更糟，但不是本次失败的原因。

### 2.2 不是 broker 坏了

| 测试 | 结果 |
|---|---|
| 全新主题生产 3 条 / 消费 3 条 | ✅ 正常 |
| 全新主题生产 5 条 / 消费 5 条 | ✅ 正常 |
| 同前缀新主题（`rsi-correctness-clean-*`）5 条 | ✅ 正常 |

⇒ broker 本身健康，问题与具体主题无关。

### 2.3 不是 `rsi-correctness` 主题损坏

删除该主题（broker 日志确认 `Topic deleted`、HTTP 204）→ 自动重建为空主题 → 重跑 →
**仍 310 秒失败**。

### 2.4 不是状态污染

重启容器（`docker restart pulsar`，就绪探测通过）→ 在全新主题上测 1000 条 → **0 条**。
⇒ 重启无法消除，是稳定行为而非脏状态。

### 2.5 ★ 根因：1000 条这个数量本身

| 消息数 | 消费结果 |
|---:|---|
| 100 | ✅ 100 |
| 500 | ✅ 500 |
| 700 | ✅ 700 |
| 900 | ✅ 900 |
| 950 | ✅ 950 |
| 990 | ✅ 990 |
| **999** | ✅ 999 |
| **1000** | ❌ **0** |
| **1001** | ❌ 0 |

**边界精确在 1000**。小于 1000 全部正常，≥1000 全部 0 条。

排除过的假设：

| 假设 | 验证 | 结果 |
|---|---|---|
| 生产端有问题 | `produce -n 1000` → `msgIn=1000` | ❌ 生产正常 |
| 接收队列太小 | `consume -q 2000`（`--queue-size` = receiverQueueSize） | ❌ 仍 0 条 |
| `-n` 参数有特殊语义 | `--help` 显示只是普通整数 | ❌ 无特殊语义 |
| 数据量问题 | 5 条 vs 1000 条同样是小消息（`-m x`） | ❌ 与体积无关 |

---

## 3. 影响面

| 项 | 影响 |
|---|---|
| `go test ./tests`（全量） | **必红**，且每次阻塞约 310 秒 |
| `go test ./...` | 同上 |
| P7a / P1-pre 的验收 | 已按 `-run` 过滤规避，但这是**规避不是修复** |
| 后续 P1a–P1f 的全量回归 | 每批验收都会撞上这条 310 秒红 |

> 这是 P1-env 为什么必须排在 P1a 之前的原因：**不修好它，后面每一批的「全量回归通过」都无从判定。**

---

## 4. 实施结果（已修复）

### 4.1 codex 复核推翻了我的两个判断

| 我原以为 | codex 纠正 | 我的核实 |
|---|---|---|
| 「500 条足以验证不丢消息」 | 原实现只统计 `got message` 出现次数，**不校验消息身份**；固定主题 + `Earliest` 可能读到历史消息，唯一订阅名阻止不了 | ✅ 成立，见 §4.2 |
| 只需降数量 | 降数量只避开僵死，**不解决身份缺失** | ✅ 正确 |

### 4.2 ★ 真实缺陷：原检查有假阳性（比僵死更严重）

原实现三件事叠加，构成「**即使生产 0 条也可能通过**」：

1. 消息内容固定 `"msg"`，无唯一标识
2. 主题固定 `rsi-correctness`，历史消息永久保留
3. 统计 `strings.Count(out, "----- got message -----")`，不看内容

⇒ 只要主题里已有 ≥ n 条历史消息，检查就会「通过」。

**实证**：我改完 token 校验后第一次跑，主题里残留 500 条历史消息，
消费端读到的全是历史消息、token 命中 **0** —— 旧实现在这里会报「收到 500 条，通过」。

### 4.3 最终修法（两件事，缺一不可）

| # | 改动 | 作用 |
|---|---|---|
| 1 | **每次唯一主题** `rsi-correctness-<nano>` | 从根上排除历史消息 |
| 2 | **消息带唯一 token** `rsi-corr-<nano>`，统计 `content:<token>` | 确保「通过」= 本次发出的消息被收到 |
| 3 | 批量 1000 → **500** | 避开环境僵死边界 |
| 4 | 新增 `dropTopic`，检查后删主题 | 否则每次检查留一个主题（比订阅泄漏更重） |

只用 1 不够：主题内重复/串话仍发现不了。
只用 2 不够：历史消息会占满 `-n n` 的消费窗口，本次消息被挤在后面 ⇒ **假失败**（实测过）。

### 4.4 验证（真实运行）

| 项 | 结果 |
|---|---|
| `TestPulsarValidateCorrectness` | ✅ PASS 10~14s，收到 500 条 |
| `TestP6PulsarEndToEnd` 单跑 ×2 | ✅ PASS 387s / 114s |
| `internal/adapter/pulsar` 全量 | ✅ ok 19.9s |
| `tests` 包（含 P6） | ✅ P6 通过；仅 `TestP4EndToEndOptimization` 红 |
| 主题残留 | ✅ 检查后 0 残留（仅剩 `rsi-bench`，Benchmark 固定主题） |

### 4.5 一个必须写清的运行前提

`dropTopic` 在 **broker 已僵死**时删不掉主题（元数据操作也失效），会累积。
所以：**跑 P6 前应确认 broker 健康**；若已累积多个 `rsi-correctness-*` 主题，
`docker restart pulsar` 后清理一次即可。

这不是本修复的缺陷，而是「僵死是不可恢复状态」的表现。修复后的正常路径不会再触发僵死（500 < 1000 边界）。

### 4.5.1 勘误：`-r` 与 `-q`（codex 指出，已核实）

初次诊断我写「`consume -r 2000` 测过 receiverQueueSize，无效」——**参数用错了**。
Pulsar 4.0.2 的 `pulsar-client consume`：

```
-q, --queue-size=<receiverQueueSize>   ← 接收队列
-r, --rate=<consumeRate>               ← 消费速率（msg/sec）
```

`-r 2000` 测的是「每秒最多消费 2000 条」，与队列无关。
已用正确的 `-q 2000` 重测：**仍然 0 条** ⇒ 结论（队列不是原因）不变，但**原证据不成立**。

这条记在这里而不是悄悄改掉：**用错参数得出的「已排除」比没排除更危险**，
它会让下一个人跳过这个方向。

### 4.5.2 顺带修掉一个既有缺陷：`runAdmin` 丢弃命令输出

codex 审出、经我核实：`runAdmin` 原来是 `_, err := runTool(...)`，
把 stdout/stderr 丢掉，error 只剩 `exit status 1`。

后果：所有按错误**内容**分流的容错全部失配——
`dropSubscription` 的 `"active connected consumers"`（412 正常竞态）
与 `dropTopic` 的 `"not found"`（幂等重入）**都是在匹配一个永远不会出现的子串**。

⇒ 容错是死代码，每轮都打无意义的「删除失败」警告。
这个缺陷**不是本次引入**，但它让 P1-env 的修复看起来没生效。

已修：`runAdmin` 把输出拼进 error。新增守卫 `TestRunAdminKeepsErrorOutput`
（断言 error 里必须含 `string(out)`，且不允许再出现 `_, err := runTool`）。
修完后运行时警告消失，证明容错真的生效了。

### 4.5.3 已知局限：同批消息共用一个 token

codex 指出：一次检查里 n 条消息共用**同一个** token，因此能发现「一条都没到」，
但**发现不了「少了一条、另一条重复送达」**（总数仍对）。

这是当前实现的真实局限，写在这里而不是假装没有。
要彻底解决需要每条消息不同 token（`pulsar-client produce -m` 每次只能一个内容，
n 条不同 token 需 n 次 produce，成本高）。
**本次不做**：冒烟级检查的目标是「通道能通、不整批丢失」，不是逐条完整性证明。

### 4.6 未修的遗留（与 P1-env 无关）

`TestP4EndToEndOptimization` 在 `tests/p4_e2e_test.go:47` 失败（`front=0`）。
**在未改动状态下同样失败**，非本次引入。已登记为独立任务，不阻塞 P1-env。

---

## 5. 环境口径（可重复）

```bash
# 1) 环境就绪检查
curl -s -o /dev/null -w "%{http_code}\n" http://127.0.0.1:8080/admin/v2/brokers/health   # 期望 200
docker exec pulsar bin/pulsar-admin brokers healthcheck                                   # 期望 ok

# 2) 清理残留订阅（幂等）
for s in $(docker exec pulsar bin/pulsar-admin topics subscriptions \
             persistent://public/default/rsi-correctness 2>/dev/null | tr -d ' \r'); do
  docker exec pulsar bin/pulsar-admin topics unsubscribe -s="$s" \
    persistent://public/default/rsi-correctness >/dev/null 2>&1
done

# 3) 1000 条边界自检（确认当前环境是哪种行为）
T="persistent://public/default/boundary-$(date +%s)"
docker exec pulsar bin/pulsar-client produce "$T" -m x -n 999  >/dev/null
docker exec pulsar bin/pulsar-client consume  "$T" -n 999 -s "s-$$" -p Earliest 2>&1 | grep -c "got message"
# 期望 999；若为 0，说明环境已退化，需重启容器
```

**「半通」的定义**（供后续判断环境是否可用）：

| 判据 | 健康 | 半通（当前） |
|---|---|---|
| admin health | 200 | 200 ✅ |
| 小批量消费（≤999） | 正常 | 正常 ✅ |
| 大批量消费（≥1000） | 正常 | **僵死** ❌ |

⇒ **只看「health 200」会误判环境可用**，这正是原来用例的 skip 守卫（「不可达才 skip」）挡不住它的原因。

---

## 6. 关于 skip 守卫（记录，不改）

`tests/p6_pulsar_e2e_test.go` 的守卫是「不可达才 skip」：

```go
if err != nil || dr.Status != StatusSuccess {
    t.Skipf("Pulsar 不可用: %v", err)   // 只挡「完全不可达」
}
```

它挡不住「可达但降级」——这正是「半通」的情形（health 200，但大批量消费僵死）。

**本次没有改这个守卫**，理由：
- 修复后 500 条已在安全区内，正常情况下不会再触发僵死；
- 如果把它改成「跑一次往返探测」，会让 skip 判断本身变慢（每次 skip 都要跑一轮）；
- 更重要的是：**改守卫属于 P6 的测试硬化，不属于 P1-env 的实现范围**。

若将来换环境又出现「可达但降级」，再按需改。

## 7. 结论

P1-env 达成目标：

- ✅ 根因定位：环境侧 1000 条消费僵死（非代码、非用法）
- ✅ 顺带修掉一个更严重的缺陷：正确性检查的假阳性
- ✅ `tests` 包的 P6 用例可稳定通过，主题零残留
- ⬜ `TestP4EndToEndOptimization` 红——既有缺陷，另立任务

**「不得靠扩大 skip 掩盖」这条守住了**：没有加任何 skip，是真正修好了检查逻辑。
