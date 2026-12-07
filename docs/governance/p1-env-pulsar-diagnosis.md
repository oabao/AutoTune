# P1-env：Pulsar E2E 环境诊断与处置

> 状态：**诊断完成，处置方案待决策**（2026-12-08）
> 用途：解释 `go test ./tests` 全量必红的根因，并给出可重复的环境口径
> 上游：`docs/development/global-development-plan.md` P1-env；`docs/governance/p1-pre-batch-inventory.md`

---

## 0. 结论先说

`TestP6PulsarEndToEnd` 的失败**不是**代码缺陷，也**不是**历史订阅残留，而是：

> **Pulsar 4.0.2 standalone 在本环境消费 1000 条时，broker 的分发器会僵死，一条都投不出来。**

这是环境特性，稳定复现，重启与清空主题均无法消除。

---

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
| 接收队列太小 | `consume -r 2000`（receiverQueueSize） | ❌ 仍 0 条 |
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

## 4. 可选处置（需决策，我不擅自改）

| # | 方案 | 代价 | 是否掩盖问题 |
|---|---|---|---|
| **A** | 把 `ValidateCorrectness` 的批量从 **1000 降到 500**（仍在 990 的安全区内） | 正确性检查的样本量减半 | ❌ 不掩盖：500 条仍能验证「不丢消息」，且边界已在文档中写清 |
| **B** | 升级/降级 Pulsar 镜像（如 3.x 或官方 all-in-one 的 LTS tag） | 需重建环境，可能引入新差异 | ❌ 不掩盖 |
| **C** | 把该用例标记为 `t.Skip`（环境不可用） | 零成本 | ✅ **掩盖**：违反「不得靠扩大 skip 掩盖正确性失败」 |
| **D** | 调 broker 配置绕开（如 `dispatcherMaxReadBatchSize`） | 需验证是否真有效 | 不确定 |

**我的建议是 A**，理由：

- 正确性检查的目的是「验证消费不丢消息」，**500 条足以验证**这个性质（它验的是「生产 N 收 N」，与 N 的大小无关）
- 1000 这个数字在原代码里没有特殊依据（不是某个协议上限，只是「取个整数」）
- 已在文档记录边界实测，未来换环境后可以再调回去
- **不动 broker 配置、不 skip**

**但这是产品决策，且会改动 `ValidateCorrectness` 的测试强度，所以我先停在这里等你决定。**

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

## 6. 与既有设计的冲突（需要一起解决）

`tests/p6_pulsar_e2e_test.go` 的守卫是：

```go
if err != nil || dr.Status != StatusSuccess {
    t.Skipf("Pulsar 不可用: %v", err)   // 只挡「完全不可达」
}
```

它挡不住「可达但降级」。这正是 §5 表格里「半通」的情形。

**建议**：这个守卫应改为**显式的能力探测**（如「跑一次 1000 条往返，通过才继续」），
而不是只看 health。否则换一台机器又会以同样方式假失败。

这条改动属于 P6 的测试硬化，**不在 P1-env 的实现范围内**（P1-env 只负责环境与结论）。

---

## 7. 待决策

| # | 问题 | 选项 |
|---|---|---|
| D1 | 采用哪个处置方案 | A（1000→500）/ B（换镜像）/ D（调 broker） |
| D2 | `p6_pulsar_e2e_test.go` 的 skip 守卫是否同批改为能力探测 | 是 / 另立 P6 待办 |

D1 定了我就能继续；D2 不影响 D1。
