# 密钥轮换预演控制台

一个使用 Go 1.24 实现的密钥轮换预演工具。控制台会复制服务配置到临时命名空间，依次执行读取、写入、派生和回滚，并输出缺少的权限、失败步骤和精确资源位置。

预演与正式轮换隔离：

- 所有读取、写入、派生、回滚和清理操作只允许作用于 `rehearsal-*` 临时命名空间。
- `Runner` 不持有生产审计写入器，预演报告只写入标准输出，不改变生产审计状态。
- `CopyServiceConfig` 只复制配置元数据并创建合成基线版本 1，禁止复制生产密钥内容。
- 即使调用方取消上下文，清理操作也会继续删除临时命名空间。

## 运行

要求 Go 1.24 或更高版本。项目只使用标准库，测试和本地运行都不需要外部数据库。

```bash
go run ./cmd/rotationctl -input examples/rehearsal-request.json
```

也可以从标准输入读取请求：

```bash
go run ./cmd/rotationctl -input - < examples/rehearsal-request.json
```

退出码：

- `0`：全部步骤通过。
- `1`：报告已生成，但存在缺权限或执行失败。
- `2`：输入、参数或 JSON 编解码错误。

## 请求格式

```json
{
  "config": {
    "service_id": "payments-api",
    "namespace": "production",
    "config_name": "payments-api",
    "secret_name": "payments-signing-key",
    "key_name": "payments-signing",
    "version": 7,
    "labels": {
      "owner": "payments-platform"
    }
  },
  "permissions": [
    "secrets.read",
    "secrets.write",
    "keys.derive",
    "secrets.rollback"
  ]
}
```

`version` 是当前生产版本号，必须大于等于 1。`labels` 可选。

权限支持命名空间范围，推荐使用完整形式，防止生产授权被误用于临时命名空间：

```text
secrets.read          全局读取权限
production:secrets.read  仅 production 命名空间
rehearsal-*:*         所有预演临时命名空间的全部权限
*:keys.derive         所有命名空间的派生权限
*                     所有命名空间、所有权限
```

控制台会检查四项权限：

| 步骤 | 权限 | 作用域 |
| --- | --- | --- |
| `read` | `secrets.read` | 临时命名空间中的密钥 |
| `write` | `secrets.write` | 临时命名空间中的密钥 |
| `derive` | `keys.derive` | 临时命名空间中的派生密钥 |
| `rollback` | `secrets.rollback` | 临时命名空间中的回滚 |

## 报告

成功报告包含 `prepare`、`read`、`write`、`derive`、`rollback` 和 `cleanup` 六个步骤。密钥内容永远不会进入报告。

缺权限时，`missing_permissions` 会一次列出所有缺失项，`failures` 给出失败详情，顶层 `failed_step` 和 `failure_location` 便于直接定位：

```json
{
  "mode": "rehearsal",
  "status": "failed",
  "failed_step": "write",
  "failure_location": "namespace/rehearsal-payments-api-abc/secret/payments-signing-key/operation/write",
  "missing_permissions": [
    {
      "step": "write",
      "permission": "secrets.write",
      "resource": "namespace/rehearsal-payments-api-abc/secret/payments-signing-key"
    }
  ],
  "production_secrets_unchanged": true,
  "production_audit_unchanged": true
}
```

各步骤状态为 `passed`、`failed` 或 `skipped`。写入失败时派生步骤会跳过，但回滚仍会执行，以便同时验证回滚权限和恢复路径。

## 接入存储

控制台通过 `rotation.SecretStore` 接入实际密钥后端。实现必须遵守以下契约：

1. `CopyServiceConfig` 仅复制服务配置元数据到目标临时命名空间。
2. 目标命名空间必须获得一个合成基线密钥版本 1，不得读取或复制生产密钥内容。
3. 所有带 `SecretRef` 的方法必须通过精确命名空间访问数据。
4. `DeleteNamespace` 必须可以安全地删除临时命名空间。

`rotation.SQLConfigRepository` 可用现有 `database/sql` 连接读取服务配置，默认查询 `key_rotation_services` 表；它不负责打开数据库或执行迁移。实际后端可以复用该配置读取方式，再实现 `SecretStore`。

## 测试

```bash
go test ./...
go test -race ./...
go vet ./...
```

测试使用内存 `SecretStore`，不连接外部数据库，覆盖：

- 六步成功流程及临时命名空间清理。
- 一次输出全部缺失权限与失败位置。
- 派生失败后仍执行回滚。
- 写入失败时跳过派生但执行回滚。
- 配置校验失败前不访问存储。
- 生产命名空间的所有变更操作都被守卫拒绝。
- 预演期间所有存储调用只指向临时命名空间。
- CLI 的 JSON 输出和退出码。

## 项目结构

```text
cmd/rotationctl/         JSON 控制台入口
rotation/types.go        请求、步骤和报告类型
rotation/engine.go       预演编排、配置校验、权限预检
rotation/steps.go        读取、写入、派生、回滚和清理
rotation/store.go        存储接口与生产命名空间守卫
rotation/memory_store.go 无外部依赖的内存实现
rotation/sql_config.go   database/sql 配置读取适配器
examples/                预演请求示例
```
