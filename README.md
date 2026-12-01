# 多规则优先级与冲突抑制

本仓库实现检测规则编排中的“多规则优先级”：同一事件命中多条重叠规则时，只保留一条主规则用于报警，其余规则进入 `suppressed_rules`，并给出抑制原因和抑制来源。

实现只使用 Go 1.24 标准库（`regexp`、`encoding/json`、`os` 等）。规则、抑制关系、到期例外和事件都保存在仓库内的 JSON 文件中，不依赖云服务。

## 目录

```text
cmd/rulectl/        CLI：validate / evaluate / conflicts / rules
rules/              配置加载、校验、优先级解析和抑制引擎
data/rules.json     规则包、规则、抑制关系、到期例外示例
data/events.json    示例事件
```

## 快速开始

```bash
go test ./...
go run ./cmd/rulectl validate
go run ./cmd/rulectl conflicts -format text
go run ./cmd/rulectl evaluate -event \
  '{"id":"inline","message":"repeat refund abuse with manual refund review"}' \
  -at 2026-12-05T00:00:00Z
```

示例输出：

```text
event evt-refund-001  at=2026-12-05T10:00:00Z  conflict=true
  primary: payments.refund-manual  package=payments  priority=400 (exception_override)
  suppressed: fraud.refund-abuse  priority=220  reason=lower_priority
  suppressed: fraud.refund-watch  priority=80  reason=lower_priority
```

`conflicts` 默认输出 JSON；`-format text` 输出上面的终端视图。`evaluate` 会输出全部事件，`conflicts` 只输出命中两条及以上规则的事件。

## 配置模型

### 包级默认值

```json
{
  "packages": [
    {"id": "payments", "name": "Payments Risk", "default_priority": 100}
  ]
}
```

`default_priority` 是包内所有规则的默认优先级。

### 单条规则覆盖

```json
{
  "id": "payments.cashout-burst",
  "package_id": "payments",
  "pattern": "(?i)cash[- ]?out.*(burst|spike)",
  "field": "message",
  "priority": 300
}
```

省略 `priority` 时使用包默认值；设置 `priority` 即为单条覆盖。`field` 支持点路径，例如 `user.email`；默认使用 `message`，设为 `*` 可匹配整个事件字段的 JSON。

### 抑制关系

```json
{
  "suppressions": [
    {
      "id": "sup-cashout-duplicate",
      "source_rule_id": "payments.cashout-burst",
      "target_rule_id": "fraud.cashout-watch",
      "reason": "payments.cashout-burst is authoritative",
      "expires_at": "2027-06-30T00:00:00Z"
    }
  ]
}
```

当 `source_rule_id` 和 `target_rule_id` 同时命中，且当前时间落在抑制窗口内时，目标规则被抑制。`starts_at` 可省略，`expires_at` 省略表示永久有效。

也可以在规则上使用简写：

```json
{"id": "rule-a", "package_id": "payments", "pattern": "x", "suppresses": ["rule-b"]}
```

### 到期例外

```json
{
  "exceptions": [
    {
      "id": "exc-refund-manual-priority",
      "rule_id": "payments.refund-manual",
      "priority": 400,
      "starts_at": "2026-12-01T00:00:00Z",
      "expires_at": "2026-12-10T00:00:00Z"
    },
    {
      "id": "exc-refund-suppression-lift",
      "suppression_id": "sup-refund-duplicate",
      "starts_at": "2026-12-01T00:00:00Z",
      "expires_at": "2026-12-10T00:00:00Z"
    }
  ]
}
```

- `rule_id` + `priority`：在窗口内临时覆盖该规则优先级。
- `suppression_id`：在窗口内临时停用一条抑制关系。
- `source_rule_id` + `target_rule_id`：不写 ID 时按关系范围停用抑制。
- 窗口结束时间为排他边界；到达 `expires_at` 后例外立即失效。

## 冲突解析顺序

1. 根据包默认值和单条覆盖算出基础优先级。
2. 应用当前有效的优先级例外。
3. 排除被当前有效抑制关系命中的目标规则。
4. 剩余规则按优先级从高到低选择主规则；同优先级以规则 ID 字典序升序决胜。
5. 其余命中规则进入被抑制列表：有显式抑制来源时标记 `explicit_suppression`，否则标记 `lower_priority`。

显式抑制优先于优先级排序：如果配置声明 A 抑制 B，B 不会因为优先级更高而重新成为主规则。抑制环会输出 `cycle_detected`，并按优先级回退选择主规则，避免没有报警。

## 冲突视图字段

`evaluate` / `conflicts` 的每条结果包含：

- `matched_rules`：命中的全部规则及最终优先级、优先级来源。
- `primary_rule`：最终命中的主规则。
- `suppressed_rules`：被抑制规则及其 `reason`、`suppressed_by`。
- `has_conflict`：是否有多条规则重叠命中。
- `applied_exceptions`：本次评估实际生效的例外。
- `cycle_detected`：抑制关系成环时的保护标记。

优先级来源 `priority_source` 的取值为 `package_default`、`rule_override` 或 `exception_override`。
