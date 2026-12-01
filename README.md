# 20261130

## 密钥轮换控制台 · 密钥清单

各服务的密钥版本散落在配置文件中，本服务提供一个集中的密钥清单页，记录每个
密钥的用途、算法、版本、负责人、所在环境和最后访问时间，并支持从服务配置文件
批量导入。

### 安全模型

- 只保存元数据与短指纹，不保存、不展示完整密钥。
- 短指纹由 `crypto/sha256` 对密钥原文取哈希后截取前 12 位十六进制字符，
  形如 `SHA256:a04532b62276`，单向不可逆。
- 导入时在内存中即时计算指纹，密钥原文不写入任何记录，函数返回后即丢弃。
- 页面与 JSON API 均仅返回短指纹，测试中包含完整密钥泄露断言。

### 技术约束

- Go 1.24，仅使用标准库：`crypto`（sha256）、`encoding/json`、`database/sql`
  以及 `net/http`、`html/template` 等，无任何第三方依赖（见 `go.mod`）。
- `internal/memdb` 是一个自实现的 `database/sql` 内存驱动，避免引入外部 SQL
  driver；仓储层仍完全通过 `database/sql` 的 `DB/Row/Rows` API 访问数据。
- 服务配置来自本地夹具 `testdata/fixtures/*.json`，其中密钥均为假数据。

### 目录结构

- `internal/security`：短指纹与稳定 ID 派生。
- `internal/memdb`：`database/sql` 内存驱动（建表、upsert、查询、更新、删除）。
- `internal/inventory`：清单领域模型与 `database/sql` 仓储。
- `internal/importer`：用 `encoding/json` 解析服务配置并导入，支持重复导入去重。
- `internal/web`：HTTP 路由与嵌入的清单页模板。
- `testdata/fixtures`：本地服务配置夹具。

### 运行

```bash
go run .                         # 默认监听 :8080，启动时自动导入本地夹具
go run . -addr :9000 -fixtures testdata/fixtures
go test ./...                    # 全部单元测试与 HTTP 端到端测试
```

打开 `http://localhost:8080/` 查看密钥清单；点击“从服务配置导入”可重新导入，
“标记已访问”会更新该密钥的最后访问时间。JSON 接口为 `GET /api/keys`。

### 服务配置格式

```json
{
  "service": "payment-service",
  "environment": "production",
  "keys": [
    {
      "id": "ps-signing",
      "purpose": "签名支付回调报文",
      "algorithm": "HMAC-SHA256",
      "version": 3,
      "owner": "alice@example.com",
      "secret": "仅用于计算指纹，不会被保存"
    }
  ]
}
```
