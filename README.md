# 20261130

Repository initialized for 20261130.

## 规则包版本发布服务

单进程 Go 服务（仅标准库），把检测规则的分发从“复制文件”升级为带版本、
内容摘要、变更摘要、灰度发布、节点确认与快速回滚的发布流程。

### 运行

```sh
go run .            # 默认 :8080，状态文件 data/state.json
# RULEPKG_ADDR=:9090 RULEPKG_DATA=/var/lib/rulepkg/state.json go run .
```

### 发布流程

1. 上传不可变版本（规则文件须为含合法 `pattern` 正则的 JSON）：
   `PUT /api/packages/{pkg}/versions/{vX.Y.Z}`，body `{"files": {"path.json": "..."}}`，
   返回版本级 `digest`（内容摘要）。同版本号内容不同会返回 409，杜绝“同名不同内容”。
2. 创建发布：`POST /api/packages/{pkg}/releases`，body `{"version": "v1.1.0", "nodes": [...]}`。
   - `nodes` 非空 = 灰度到指定节点；为空 = 全量（目标为全部已注册节点）。
   - 响应含内容摘要 `digest` 和 `change_summary`（相对当前版本的 added/removed/modified）。
3. 节点确认：`POST /api/releases/{id}/ack`，body `{"node": "n1", "digest": "..."}`。
   摘要与发布摘要不一致会被拒绝；**全部目标节点确认前状态保持 `publishing`，
   不会显示为全量成功**；全部确认后为 `success`。
4. 快速回滚：`POST /api/releases/{id}/rollback`，立即以旧版本生成一次新发布
   （沿用原目标节点），同样需节点确认后才算成功。

### 查询

- `GET /api/nodes`：每个节点当前运行的版本与摘要，回答“服务器在跑哪个版本”。
- `GET /api/releases/{id}`：发布状态与逐节点确认进度。
- `GET /api/packages/{pkg}/versions` / `.../releases`：版本与发布历史。
- `POST /api/nodes/register`：节点上线/心跳注册。

### 测试

```sh
go test ./...
```
