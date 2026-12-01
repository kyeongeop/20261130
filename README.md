# 跨环境密钥轮换控制台

Go 1.24 实现的密钥轮换服务。它解决测试环境已完成轮换、生产环境仍停留在旧计划时的状态盲区，并提供计划复制、多环境同步、逐环境暂停与回滚。

## 核心行为

- 跨环境看板展示每个环境的计划版本、密钥版本、同步来源、最近同步时间和计划版本落后量。
- 计划与密钥严格分离：同步和复制只搬运计划配置，目标环境保留自己的密钥版本。
- `test -> prod` 等传播失败时，环境被标记为 `out_of_sync`，看板持续显示自何时失联以及失联秒数。
- 暂停、恢复和回滚只作用于指定环境。回滚会恢复该环境自己的计划与密钥快照。
- 所有操作写入审计事件；密钥只保存 SHA-256 指纹，不保存或返回密钥材料。

## 运行

```bash
go run ./cmd/keyrotation -addr :8080
```

启动后会生成一个可直接观察的演示：测试环境已经进入计划 v2，生产环境仍是 v1，并显示失联时间。访问 `http://localhost:8080` 打开可视化看板。

```bash
go test ./...
```

测试全部使用进程内 `MemoryStore`，不连接外部数据库。

## HTTP API

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `GET` | `/api/dashboard` | 跨环境版本与同步状态看板 |
| `POST` | `/api/sync` | 从同步源向多个目标传播计划 |
| `POST` | `/api/plans/copy` | 复制计划，不复制密钥 |
| `POST` | `/api/environments/{id}/pause` | 独立暂停环境 |
| `POST` | `/api/environments/{id}/resume` | 独立恢复环境 |
| `POST` | `/api/environments/{id}/rollback` | 恢复到该环境上一版本快照 |
| `POST` | `/api/environments/{id}/rotate-key` | 生成并激活新的环境本地密钥版本 |
| `POST` | `/api/environments/{id}/plans` | 在指定环境启用计划 |
| `POST` | `/api/environments` | 创建环境 |

示例：

```bash
curl -s localhost:8080/api/dashboard

curl -s -X POST localhost:8080/api/sync \
  -H 'Content-Type: application/json' \
  -d '{"source_environment":"test","target_environments":["prod"]}'

curl -s -X POST localhost:8080/api/environments/prod/pause
curl -s -X POST localhost:8080/api/environments/prod/rollback
```

同步结果中的 `key_copied` 始终为 `false`。生产接入时可将 `Store` 换成 `SQLStore`：

```go
store := rotation.NewSQLStore(db)
if err := store.Migrate(ctx); err != nil {
    log.Fatal(err)
}
service := rotation.NewService(store)
```

`SQLStore` 仅依赖标准库 `database/sql`，使用 PostgreSQL 风格的 `$1` 占位符；调用方自行注册数据库驱动。当前可运行入口默认使用无外部依赖的 `MemoryStore`。
