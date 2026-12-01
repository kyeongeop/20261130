# 密钥轮换控制台（Secret Rotation Console）

轮换共享密钥前，用配置、部署清单和运行记录构建**密钥依赖图**，区分直接读取、缓存和派生使用；依赖信息缺失的服务标记为 `unknown`，保留在图中并强制进入人工复核，绝不自动排除。

单个 Go 服务进程，仅使用标准库：`crypto/hmac`、`crypto/sha256`、`crypto/rand`（HKDF-SHA256 与指纹）、`encoding/json`、`database/sql`（自研 `filedb` 驱动，JSON 文件持久化）、`net/http`（API 与内嵌控制台页面）。`go.mod` 声明 `go 1.24`。

## 证据来源

- 配置快照（JSON）：`POST /api/evidence/config`，见 `testdata/config.json`
- 部署清单（JSON，环境变量/挂载卷风格）：`POST /api/evidence/deployment`，见 `testdata/deployment.json`
- 运行记录（JSONL，每行一条）：`POST /api/evidence/runtime`，见 `testdata/runtime.jsonl`

三类证据归一化为 `model.Evidence`，通过 `database/sql` 预处理语句写入 `filedb`。相同服务/来源/密钥且指纹、用法、动作一致的记录按重复跳过，接入保持幂等。

## 依赖分类

- `direct`：直接读取密钥（如 `secret_read`、环境变量注入）
- `cache`：持有缓存副本，记录 TTL、刷新方式、启动预热等 `cache` 细节
- `derived`：通过 HKDF-SHA256 派生使用，生成 secret → child secret 的派生边与派生指纹

一条服务-密钥边可以同时具备多种用法，`usages` 全量保留，`primary` 按 direct > cache > derived 取最强关系。运行动作无法识别或缺少密钥/用法信息时，边与服务均标记 `unknown` 并记录原因。

## 轮换影响

`GET /api/impact?secret=<name>` 返回爆炸半径报告：

- `known_affected`：已确认受影响服务，含沿派生链传递的路径 `path`
- `unknown_affected`：与目标密钥（或其派生物）有关但信息不足的服务
- `unknown_services`：完全无法证明与密钥无关的 unknown 服务，对任何轮换都强制列出
- `requires_manual_review`：只要存在 unknown 即为 `true`

## 快速开始

```bash
go test ./...
go run . -addr :8080 -data data/evidence.json
```

另开终端接入示例证据并查询：

```bash
curl -s -X POST localhost:8080/api/evidence/config \
  -H 'Content-Type: application/json' --data @testdata/config.json
curl -s -X POST localhost:8080/api/evidence/deployment \
  -H 'Content-Type: application/json' --data @testdata/deployment.json
curl -s -X POST localhost:8080/api/evidence/runtime \
  -H 'Content-Type: application/json' --data-binary @testdata/runtime.jsonl
curl -s 'localhost:8080/api/graph'
curl -s 'localhost:8080/api/impact?secret=master-signing-key'
```

浏览器打开 `http://localhost:8080/` 可查看内嵌控制台。`-reset` 启动时清空证据，`POST /api/reset` 运行期清空。
