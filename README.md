# rotctl — 密钥轮换失效引用清理控制台

旧密钥停用后，扫描本地配置、环境文件和任务定义中的旧版本引用，生成可执行的
JSON 清理清单并执行清理。**清理失败绝不会自动把旧密钥重新激活**：失败条目被
标记为 `failed`/`drifted`，旧密钥停留在 `deactivating`，只能由运维显式
`reactivate --confirm` 手动恢复。

仅使用 Go 标准库（Go 1.24）：`crypto/sha256`（指纹与条目 ID）、`encoding/json`
（清单与状态文件）、`database/sql`（状态存储，内置 JSON 文件后端驱动）。

## 用法

```sh
# 1. 扫描，生成可执行清理清单
rotctl scan --root /etc/myapp \
  --old-key api-key-v2 [--old-key-file old.key] \
  --new-key api-key-v3 --out checklist.json

# 2. 执行清理（原地改写，保留 .rotbak 备份，结果写入状态库）
rotctl apply --checklist checklist.json --db rotstate.json

# 3. 查看密钥状态与条目统计
rotctl status --db rotstate.json

# 手动应急恢复（唯一允许重新激活的路径，需显式确认）
rotctl reactivate --db rotstate.json --key api-key-v2 --confirm
```

密钥状态机：`active → deactivating → deactivated → retired`，只允许前进；
`apply` 全部成功才把旧密钥推进到 `deactivated`，任何失败都会以非零码退出并
保持旧密钥处于停用方向的状态。

## 构建与测试

```sh
go build ./... && go test ./...
```
