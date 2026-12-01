# 生产密钥轮换控制台

一个本地运行的 Go 1.24 密钥轮换控制台。所有状态写入仓库内的 SQLite 文件，不依赖云服务。

高风险动作采用双人审批（four-eyes）：

- 销毁生产密钥
- 缩短密钥轮换窗口
- 关闭审计

申请人与审批人必须是不同的管理员。审批通过后，只有原申请人能在执行有效期内确认执行；任何审批过期后都不能复用，必须重新发起申请。

## 快速启动

需要 Go 1.24 或更高版本。

```bash
KEY_CONSOLE_ADMIN1_PASSWORD='replace-with-strong-password-1' \
KEY_CONSOLE_ADMIN2_PASSWORD='replace-with-strong-password-2' \
go run ./cmd/key-console
```

打开 <http://127.0.0.1:8080>，使用默认管理员 `alice` 和 `bob` 登录。密码至少 12 个字符。若未提供密码环境变量，首次启动会为缺失的账号生成随机密码并只在启动日志中输出一次。

首次启动会在 `data/key-console.db` 创建数据库。默认还会写入两个示例生产密钥；使用 `KEY_CONSOLE_SEED_DEMO=false` 可禁用示例数据。

## 配置

| 环境变量 | 默认值 | 说明 |
| --- | --- | --- |
| `KEY_CONSOLE_DB_PATH` | `data/key-console.db` | 仓库内 SQLite 文件路径 |
| `KEY_CONSOLE_LISTEN_ADDR` | `127.0.0.1:8080` | HTTP 监听地址 |
| `KEY_CONSOLE_ADMIN1_USERNAME` | `alice` | 首个管理员用户名 |
| `KEY_CONSOLE_ADMIN2_USERNAME` | `bob` | 第二个管理员用户名 |
| `KEY_CONSOLE_ADMIN1_PASSWORD` | 随机生成 | 首个管理员初始密码 |
| `KEY_CONSOLE_ADMIN2_PASSWORD` | 随机生成 | 第二个管理员初始密码 |
| `KEY_CONSOLE_SEED_DEMO` | `true` | 空库时写入示例密钥 |
| `KEY_CONSOLE_APPROVAL_TTL` | `30m` | 待审批有效期 |
| `KEY_CONSOLE_EXECUTION_TTL` | `10m` | 审批通过后执行有效期 |
| `KEY_CONSOLE_SECURE_COOKIES` | `false` | TLS 部署时设为 `true` |

初始管理员只会在空库时创建，环境变量不会覆盖已有凭据。生产部署应通过 TLS 反向代理访问，并开启 `KEY_CONSOLE_SECURE_COOKIES=true`。

## 审批规则

1. 任一管理员发起高风险动作申请，填写原因；动作不会立即执行。
2. 另一位管理员批准或驳回，申请人不能审批自己的申请。
3. 批准后的动作仍处于未执行状态，只有原申请人可以确认执行。
4. 待审批超时或批准后的执行窗口超时，审批单变为 `expired`，不能再次批准或执行。
5. 执行时会在同一个数据库事务中重新校验当前密钥/设置状态并应用动作，防止过期审批覆盖新状态。

直接执行的安全动作包括密钥轮换和重新开启审计。重新开启审计无需审批；关闭审计仍需双人审批。

## 审计与持久化

- 使用 `database/sql` 和纯 Go SQLite 驱动，数据库文件位于仓库内。
- 密码使用随机盐和 PBKDF2-SHA256 保存；会话令牌仅以 SHA-256 摘要落库。
- Cookie 为 `HttpOnly`、`SameSite=Strict`；所有变更请求要求会话绑定的 CSRF token。
- 审计事件使用 SHA-256 前序哈希链，控制台会显示链完整性。
- 审计关闭期间不记录常规业务事件，但审批申请、批准、驳回、过期、执行和审计开关等安全事件始终强制留痕。

## API

所有 API 使用 JSON。除登录外，请求需要会话 Cookie；变更请求还需 `X-CSRF-Token` 请求头。

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `POST` | `/api/login` | 登录 |
| `POST` | `/api/logout` | 退出 |
| `GET` | `/api/state` | 当前用户、密钥、审批和审计状态 |
| `GET` | `/api/keys` | 密钥列表 |
| `POST` | `/api/keys/{id}/rotate` | 直接轮换密钥 |
| `GET` | `/api/approvals` | 审批列表 |
| `POST` | `/api/approvals` | 创建高风险动作申请 |
| `POST` | `/api/approvals/{id}/approve` | 由另一位管理员批准 |
| `POST` | `/api/approvals/{id}/reject` | 由另一位管理员驳回 |
| `POST` | `/api/approvals/{id}/cancel` | 申请人撤回待审批申请 |
| `POST` | `/api/approvals/{id}/execute` | 原申请人执行已批准动作 |
| `POST` | `/api/settings/audit/enable` | 直接重新开启审计 |
| `GET` | `/api/audit` | 审计事件与哈希链完整性 |

创建申请的示例：

```json
{
  "action": "rotation.shorten",
  "target_id": "key-prod-signing",
  "payload": { "window_days": 30 },
  "reason": "缩短敏感签名密钥的轮换周期"
}
```

支持的动作值为 `key.destroy`、`rotation.shorten` 和 `audit.disable`。`rotation.shorten` 的新窗口必须严格小于当前值。

## 验证

```bash
go test ./...
go vet ./...
```

测试覆盖申请人自批拒绝、批准人越权执行、待审批过期、执行窗口过期、状态变化后的二次校验、审计关闭/恢复，以及完整 HTTP 登录、CSRF 和双人审批流程。
