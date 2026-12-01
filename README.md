# 密钥轮换控制台 — 到期通知服务

单个 Go 服务进程，解决“密钥临近过期缺少统一提醒、往往等到服务故障才发现”的问题。
服务依据**到期日、轮换所需时间、服务重要性**生成提醒计划，支持负责人确认
（acknowledgment）与静默期，并强制规定：**一次确认对同一密钥的静默不得超过
一个提醒周期**。

仅使用 Go 1.24 标准库：`crypto`（AES-GCM、HMAC、随机数）、`encoding/json`、
`database/sql`，外加自带的 `keyfile` 驱动（基于 JSON 文件持久化，无需外部数据库）。

## 设计要点

- **轮换截止时间** = 到期时间 − 轮换所需时间（`rotationLeadSec`），提醒围绕该截止时间排布。
- **重要性分级**决定提醒节奏（`internal/notify/plan.go`）：

  | 重要性 | 提醒周期（= 静默上限） | 提前窗口 | 逾期节奏 |
  |---|---|---|---|
  | critical | 12h | 14d | 6h |
  | high | 24h | 10d | 12h |
  | standard | 3d | 7d | 24h |
  | low | 7d | 5d | 3d |

- **静默期硬约束**：`ClampSilence` 把任何确认请求收敛到“一个周期”。请求大于上限会被
  截断并在响应中返回 `clampedToCap:true`；静默到期后提醒自动恢复，无法长期关闭。
- **负责人确认鉴权**：创建密钥时一次性返回 HMAC-SHA256 负责人令牌，确认接口校验令牌，
  伪造令牌返回 401。
- **逾期防洪水**：首次发现逾期立即产生一个锚点提醒，之后严格按逾期节奏的固定槽位生成，
  多次调度 tick 不会重复轰炸。
- **静态加密**：密钥材料用 AES-256-GCM 加密后落盘，主密钥文件权限 0600。
- **单进程调度**：内置 ticker 周期运行 `Engine.Tick`，同步计划、处理到期、按静默状态
  决定 `delivered` 或 `suppressed`。

## 目录结构

```
cmd/server/          进程入口：装配存储、调度器、HTTP 服务
internal/notify/     领域规则：分级、提醒计划、静默上限
internal/secure/     AES-GCM、随机密钥、HMAC 负责人令牌
internal/filedrv/    database/sql 驱动（JSON 文件、事务、原子写入）
internal/store/      表结构与仓储（keys / reminders / acknowledgments）
internal/engine/     调度引擎：计划同步、到期处理、确认与静默
internal/api/        net/http + encoding/json 的 REST 接口
```

## 运行

```bash
go run ./cmd/server
# 可选环境变量
# ADDR=:8080  DATA_FILE=data/console.json  MASTER_KEY_FILE=data/master.key  TICK_INTERVAL_SEC=60
```

## HTTP 接口

| 方法 | 路径 | 说明 |
|---|---|---|
| POST | `/api/v1/keys` | 登记密钥，返回提醒计划所需信息与一次性负责人令牌 |
| GET | `/api/v1/keys` | 列出密钥（不含令牌与明文） |
| GET | `/api/v1/keys/{id}` | 单个密钥 |
| GET | `/api/v1/keys/{id}/plan` | 生成的提醒计划与静默上限 |
| GET | `/api/v1/keys/{id}/reminders` | 该密钥的提醒记录 |
| POST | `/api/v1/keys/{id}/acknowledgments` | 负责人确认，静默被限制在一个周期内 |
| GET | `/api/v1/keys/{id}/silence` | 当前静默状态与上限 |
| POST | `/api/v1/keys/{id}/rotate` | 轮换密钥/更新到期日并重建计划 |
| GET | `/api/v1/notifications` | 已投递/已抑制的通知流 |
| GET | `/healthz` | 健康检查 |

### 快速示例

```bash
# 1) 登记一个 high 级、24h 轮换前置时间的密钥
curl -s -X POST localhost:8080/api/v1/keys -H 'Content-Type: application/json' -d '{
  "name":"payment-signing","owner":"payments-team","secret":"raw-secret",
  "severity":"high","rotationLeadSec":86400,
  "expiresAt":"2026-12-20T02:30:00Z"}'

# 2) 查看提醒计划（含 silenceCapSec）
curl -s localhost:8080/api/v1/keys/1/plan

# 3) 负责人确认：请求静默 10 天，会被收敛为 high 的一个周期（1 天）
curl -s -X POST localhost:8080/api/v1/keys/1/acknowledgments \
  -H 'Content-Type: application/json' \
  -d '{"owner":"payments-team","ownerToken":"<创建时返回的令牌>","silenceSec":864000}'
```

## 测试

```bash
go test ./...
go test -race ./...
```
