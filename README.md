# 密钥轮换控制台（含轮换回滚）

Go 1.24 实现的分阶段密钥轮换控制台。只用标准库：`crypto`（AES-256 密钥生成与校验）、
`encoding/json`（持久化与 CLI 输出）、`database/sql`（状态持久化，配合仓库内置的零依赖
JSON 驱动 `internal/jsonstore`）。无任何外部模块、无 cgo，离线干净目录可一次构建并测试通过。

## 轮换阶段与回滚边界

| 阶段 | 动作 | 是否允许自动回滚 |
| --- | --- | --- |
| `generate_new_key` | 生成新密钥版本，旧密钥保持可读 | 是（无可回退阶段时返回 `ErrNoRollback`） |
| `dual_write` | 新旧密钥同时可读 | 是 |
| `rollout_new_key` | 新密钥提升为活跃版本 | 是 |
| `verify_all_services` | 用新密钥验证所有已知服务 | 是 |
| `revoke_old_read` | 关闭旧密钥读取权限（材料仍保留） | 是 |
| `destroy_old_key` | 不可逆销毁旧密钥材料 | **否，阻断并进入人工恢复** |
| `complete` | 轮换完成 | 否 |

回滚（自动或人工触发）会：

1. 反向撤销当前阶段产生的变更；
2. 重新开放旧版本密钥的读取权限，并恢复其活跃状态；
3. 用旧版本密钥重新验证所有已知服务，全部通过后才把状态置为 `rolled_back`；
4. 全过程写入审计日志（`rotation_events`）。

一旦进入 `destroy_old_key`（销毁可能已经开始），自动回滚被阻断：状态置为
`manual_recovery`，创建人工恢复任务并返回 `ErrManualRecoveryRequired`。操作员从离线备份
恢复密钥后，通过 `recovery <id> resolve <note>` 关闭任务。

## 目录结构

- `internal/rotation`：状态机、回滚编排、人工恢复、审计与 `database/sql` 存储层。
- `internal/jsonstore`：注册名 `jsonstore` 的 `database/sql` 驱动（JSON 文件、事务快照、
  原子写、自增列），支持轮换所需的 SQL 子集。
- `cmd/keyrotation`：命令行控制台与文件版密钥库，状态跨进程持久化。

## 命令

```bash
go build ./...
go test ./...

go run ./cmd/keyrotation -db state.json start
go run ./cmd/keyrotation -db state.json advance <rotation-id>
go run ./cmd/keyrotation -db state.json rollback <rotation-id>
go run ./cmd/keyrotation -db state.json status <rotation-id>
go run ./cmd/keyrotation -db state.json journal <rotation-id>
go run ./cmd/keyrotation -db state.json recovery <rotation-id> [resolve <note>]
```

`-db` 可放在子命令前或后；审计事件以 JSON Lines 输出到 stderr，业务结果输出到 stdout。

## 干净目录验收

```bash
GOPROXY=off go build ./... && GOPROXY=off go test ./... && GOPROXY=off go vet ./...
```
