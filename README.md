# 密钥轮换控制台（本地审计版）

基于 Go 1.24 标准库实现的本地密钥轮换控制台。密钥操作不再只写普通应用
日志，而是同时写入一份**独立的追加式审计文件**。查看元数据、轮换、暂停、
回滚和销毁都会记录主体、原因、请求标识、操作对象与操作细节。

项目只使用标准库和仓库内代码，不依赖外部模块、数据库服务或网络：

- `crypto/*`：生成密钥材料、AES-256-GCM 静态加密、SHA-256 审计哈希链。
- `encoding/json`：审计 JSONL、密钥状态和文件夹具编解码。
- `database/sql`：密钥状态通过标准 SQL 接口读写，驱动为仓库内的 JSON
  文件夹具。
- `flag`：本地命令行控制台。

## 运行

```bash
go build -o keyconsole ./cmd/keyconsole

./keyconsole create \
  --data-dir .keyconsole \
  --key payments-signing \
  --name "Payments signing key" \
  --subject alice@example.com \
  --reason "initial fixture" \
  --request-id req-create-1
```

每个查看或变更命令都必须提供：

```text
--subject   <操作主体>
--reason    <操作原因>
--request-id <调用方请求标识>
```

也可以使用 `--actor` 作为 `--subject` 的别名。

## 命令

| 命令 | 说明 | 必需参数 |
| --- | --- | --- |
| `create` | 创建本地密钥及版本 1 | `--key`、审计三字段 |
| `metadata` | 查看不含密钥材料的元数据 | `--key`、审计三字段 |
| `rotate` | 生成并激活新版本 | `--key`、审计三字段 |
| `pause` | 暂停密钥，阻止继续轮换 | `--key`、审计三字段 |
| `rollback` | 激活未销毁的历史版本 | `--key --version N`、审计三字段 |
| `destroy` | 销毁整个密钥或指定版本 | `--key`、审计三字段；`--version 0` 销毁整把密钥 |
| `audit` | 校验哈希链后输出只读审计记录 | 无 |
| `verify` | 只校验审计链 | 无 |

`metadata` 只返回版本号、指纹、状态和时间；密文材料及其字段不会进入
元数据或审计记录。

常用路径参数：

```text
--data-dir DIR     默认 .keyconsole
--state-file PATH  默认 <data-dir>/keys.json
--audit-file PATH  默认 <data-dir>/audit.jsonl
--master-key PATH  默认 <data-dir>/master.key
```

退出码：`0` 成功；`1` 存储、哈希链或操作失败；`2` 参数错误。

## 审计保证

审计文件与普通应用日志完全分离，默认路径为
`<data-dir>/audit.jsonl`（头部锚点为 `audit.jsonl.head`），每行一个 JSON
记录：

```json
{
  "sequence": 3,
  "timestamp": "2026-12-01T02:03:04.123456789Z",
  "action": "rotate",
  "subject": "alice@example.com",
  "reason": "scheduled maintenance",
  "request_id": "req-rotate-7",
  "resource": "payments-signing",
  "resource_type": "key",
  "details": {"from_version": 1, "to_version": 2},
  "previous_hash": "...",
  "hash": "..."
}
```

实现约束：

- 文件只以 `O_CREATE|O_WRONLY|O_APPEND` 打开，单条记录写入后执行 `fsync`。
- 包内只有 `Append` 和只读查询 API，不存在更新、删除、截断或重写入口。
- CLI 不提供编辑、删除、截断审计记录的子命令；`audit` 和 `verify` 只读。
- 审计目录权限为 `0700`，审计文件权限为 `0600`。
- 每条记录包含上一条记录的哈希，并用 SHA-256 覆盖除自身哈希外的全部字段。
- 独立头部锚点保存最后序号与哈希，用于发现末尾记录被截断或审计文件被删除。
- 打开已有日志、读取和追加前都会验证序号、前后哈希链接、内容哈希和头部锚点；
  手工改写、截断或删除记录会返回 `audit: append-only log integrity check failed`。
- 操作在状态变更前先追加审计；如果审计写入失败，轮换等状态变更不会执行。

完整性哈希链能发现直接篡改，但无法替代操作系统级不可变存储。生产环境如需
防止同机高权限用户删除文件，应把审计目录挂载到远端只追加存储或启用操作
系统级 append-only 保护。

## 操作语义

- **轮换**：创建新版本并设为当前版本；暂停或已销毁的密钥不能继续轮换。
- **暂停**：设置密钥状态为 `paused`，阻止新轮换；回滚或销毁仍可执行。
- **回滚**：只能选择存在且未销毁的版本，并恢复密钥为 `active`。
- **销毁版本**：清除该版本密文并标记为销毁；若销毁当前版本，当前版本归零。
- **销毁整把密钥**：清除全部版本密文，密钥进入终态 `destroyed`。

## 目录结构

```text
audit/                  追加式审计事件、哈希链校验与测试
rotation/               密钥领域模型、AES-GCM、操作服务
rotation/sqlfile.go     database/sql 的本地 JSON 文件夹具驱动
rotation/sqlstore.go    基于 database/sql 的密钥状态存储
cmd/keyconsole/         命令行控制台与端到端测试
```

## 测试

```bash
go test ./...
go test -race ./...
go vet ./...
```

测试覆盖：

- 五类操作及创建操作的审计字段完整性。
- 审计文件追加后旧前缀逐字节不变。
- 缺少主体、原因或请求标识时拒绝操作且不写记录。
- 审计记录被改写后读取、打开和 `verify` 均失败。
- 审计不可写时状态变更不落地。
- 密钥元数据不包含密文材料。
- `database/sql` 文件夹具重启后状态仍可恢复。
