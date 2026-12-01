# 日志脱敏处理服务（按租户应用策略）

多个团队共用同一套脱敏服务，但每个租户的敏感字段定义与保留期限不同。
本服务基于 Go 1.24 实现，仅依赖标准库（`bufio`、`encoding/json`、`os` 等），
无任何第三方依赖。

## 核心约束

- **租户策略选择**：策略文件按租户声明字段规则（`redact` / `hash` / `mask`）
  与 `retention_days`，任务创建时绑定租户。
- **规则集锁定**：任务绑定租户后不能切换规则集，`Task.Rebind` 一律返回
  `ErrRuleSetLocked`，即使目标是同一租户也拒绝。
- **管理员总览最小化**：`AdminOverview` 只返回租户计数、任务/行数/脱敏行数，
  以及字段与动作的策略摘要，不包含任何日志原文或脱敏后内容。
- **跨租户导出阻断**：导出时校验调用方租户与任务绑定租户，不一致即返回
  `ErrCrossTenantExport`，且不会向输出写入任何数据。
- **保留期限**：按租户 `retention_days` 计算截止时间，超期数据返回
  `ErrRetentionExpired`。

## 目录结构

- `internal/policy`：租户策略模型、校验、JSON 文件加载。
- `internal/masking`：按租户字段规则脱敏 JSONL 日志行。
- `internal/task`：任务实体，绑定后规则集锁定。
- `internal/service`：任务注册表、摄取、导出阻断、保留期限、管理员总览。
- `internal/bufiojson`：`bufio` 流式读写辅助。
- `cmd/logmask`：CLI 入口（`process` / `overview`）。
- `testdata`：示例策略与 JSONL 日志。

## 构建与测试

```sh
go build ./...
go test ./...
```

干净目录离线验收（`GOPROXY=off`，无外部模块可拉取）：

```sh
tmpdir=$(mktemp -d)
rsync -a --exclude .git --exclude artifacts ./ "$tmpdir"/
(cd "$tmpdir" && GOPROXY=off go build ./... && GOPROXY=off go test ./...)
```

## CLI 用法

```sh
go run ./cmd/logmask process \
  -policies testdata/policies.json \
  -tenant team-payments \
  -input testdata/payments.jsonl \
  -output /tmp/masked.jsonl

# 以其他租户身份请求导出会被明确阻断
go run ./cmd/logmask process \
  -policies testdata/policies.json \
  -tenant team-payments \
  -input testdata/payments.jsonl \
  -output /tmp/blocked.jsonl \
  -export-as team-health
# 输出: logmask: service: cross-tenant export is blocked

go run ./cmd/logmask overview -policies testdata/policies.json
```
