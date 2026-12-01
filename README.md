# 日志脱敏处理服务 —— 规则编辑与校验

单进程 Go 服务，把脱敏规则从“写死在代码里、改字段必须发版”升级为
**可视化规则编辑 + 保存前校验 + 版本化发布**。仅依赖 Go 1.24 标准库
（`bufio`、`encoding/json`、`os`、`net/http`、`embed`、`crypto/sha256` 等）。

## 快速开始

```bash
go run ./cmd/masksrv -addr :8080 -file data/rules.json
# 浏览器打开 http://localhost:8080
```

也可用环境变量 `MASK_ADDR`、`MASK_RULE_FILE` 覆盖默认值。
规则文件在首次启动时自动创建并写入内置示例规则，写入采用
临时文件 + `os.Rename` 原子替换，避免半写文件。

## 规则能力

- **字段路径**：点号对象路径、数组下标与通配符，如 `user.phone`、
  `items[0].id`、`*.password`、`items[*].id`。
- **值类型**：`string` / `number` / `boolean` / `*`，类型不匹配的字段跳过。
- **脱敏动作**：`mask`（遮蔽，支持保留前/后缀与自定义遮蔽字符）、
  `hash`（SHA-256 截断哈希）、`remove`（删除字段/数组置空）、
  `keep`（保留，配合高优先级覆盖其它规则）。
- **上下文例外**：当上下文字段等于指定值时跳过本规则，例如
  `env ∈ {dev,test}` 时开发环境不脱敏。
- **优先级**：数字越小越先执行，同一路径由第一条命中的规则生效；
  同路径且同优先级的启用规则判定为**未消解冲突**，阻止发布。

## 保存前校验与发布闸门

校验在保存草稿和发布两个节点执行：

- 错误（非法路径、非法值类型/动作、重复 ID、负优先级、未消解优先级
  冲突等）会阻止发布，HTTP 返回 `422`，**错误规则永远无法进入当前生效版本**。
- 警告与已由优先级消解的冲突不阻止发布，但始终在“校验与冲突”页展示。
- 草稿可以带错误保存，便于继续编辑；生效版本（active）只在发布成功时变化，
  每次发布生成不可变快照，支持一键回滚到历史版本（保留最近 20 个版本）。

## HTTP API

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/state` | 草稿/生效规则、当前版本与最新校验报告 |
| GET | `/api/rules/draft` | 草稿规则 |
| GET | `/api/rules/active` | 当前生效规则与版本号 |
| POST | `/api/rules/validate` | 仅校验请求体中的规则，不落盘 |
| PUT | `/api/rules/draft` | 校验并保存草稿（active 不变） |
| POST | `/api/rules/publish` | 校验通过才发布为新的生效版本，否则 422 |
| GET | `/api/versions` | 版本快照列表 |
| POST | `/api/versions/{v}/rollback` | 回滚草稿与生效版本到指定快照 |
| POST | `/api/mask` | 对 `entry` 应用生效规则（或请求体内临时规则）脱敏 |

示例：

```bash
curl -s -X POST localhost:8080/api/mask \
  -H 'Content-Type: application/json' \
  -d '{"entry":{"user":{"phone":"13812345678"}}}'
```

## 目录结构

```
cmd/masksrv/          进程入口、优雅关停
internal/rules/       规则模型、字段路径解析、校验/冲突检测、文件存储与版本
internal/mask/        脱敏引擎（路径导航、例外、类型匹配与动作实现）
internal/server/      HTTP API 与 go:embed 内嵌可视化页面（web/）
data/                 规则 JSON 存储目录（运行时生成）
```

## 测试

```bash
go test ./...        # 单元测试：路径解析、校验冲突、发布闸门、引擎行为
go test -race ./...  # 带竞态检测
```
