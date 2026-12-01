# 日志脱敏规则本地评测

本仓库提供日志脱敏处理服务的“规则评测”功能。它用仓库内的 JSON 规则和样本，
在单次运行中同时检查：

- `needs_redaction`：必须脱敏的敏感样本；
- `keep`：必须保留的正常诊断样本；
- `boundary`：空值、占位符、近似键名、格式变体等边界样本。

运行结果逐例输出 `hit`、`missed_redaction`、`false_redaction`、`retained`，
并给出实际命中的规则来源。每次运行都会把规则版本、规则内容摘要、样本版本、
样本摘要和失败样本清单追加到本地 JSONL 历史。

实现只使用 Go 1.24、`bufio`、`encoding/json` 和 `os`，不依赖云服务。

## 快速开始

在仓库根目录执行：

```sh
go run ./cmd/rules-eval
```

默认行为：

- 读取 `testdata/rules/rules.json`；
- 读取 `testdata/evaluation/cases.json`；
- 将报告写到 `testdata/history/last-report.json` 并同时输出到标准输出；
- 将本次结果追加到 `testdata/history/evaluations.jsonl`；
- 标准错误输出一行计数摘要；
- 存在漏脱敏或误脱敏时以退出码 `1` 结束，配置或文件错误时以 `2` 结束。

可以覆盖全部本地路径：

```sh
go run ./cmd/rules-eval \
  -rules testdata/rules/rules.json \
  -cases testdata/evaluation/cases.json \
  -history /tmp/rule-history.jsonl \
  -report /tmp/rule-report.json
```

运行测试：

```sh
go test ./...
```

## 仓库结构

```text
cmd/rules-eval/       单次运行入口、参数解析和输出
internal/redaction/   键值规则匹配、占位值跳过和规则来源记录
internal/evaluation/  样本校验、结果分类、报告和历史记录
testdata/rules/       版本化规则 JSON
testdata/evaluation/  版本化本地评测样本 JSON
testdata/history/     运行时生成的报告与 JSONL 历史
```

## 规则格式

规则文件必须声明版本，每条规则用稳定的 `id` 和可追溯的 `source` 标识：

```json
{
  "version": "2026.11.1",
  "rules": [
    {
      "id": "phone",
      "source": "testdata/rules/rules.json#phone",
      "kind": "key",
      "keys": ["phone", "mobile", "contact_phone"],
      "replacement": "[REDACTED]",
      "skip_values": ["unknown", "n/a", "-", "[REDACTED]", "***"]
    }
  ]
}
```

- `kind` 当前支持 `key`，匹配完整的键名，不会把 `phone_count` 当成 `phone`；
- 键名附近的 `=` 或 `:` 用于划定值边界，单引号和双引号会原样保留；
- `skip_values` 中的占位值不脱敏，空值也自动跳过；
- `take_rest` 用于 `Authorization` 这类值内含空格的头字段，值一直取到逗号、
  分号、换行或行尾；
- `source` 会进入报告的 `rule_sources`、`missing_rule_sources` 和
  `unexpected_rule_sources`，用于定位具体规则。

## 样本格式

每个样本必须属于三类之一。期望脱敏的样本要写明规则 ID；可选的 `output`
会做完整结果比对，防止“替换了但格式错误”被算作命中。

```json
{
  "version": "2026.11.1",
  "cases": [
    {
      "id": "phone-plain",
      "category": "needs_redaction",
      "input": "phone=13800138000 status=ok",
      "expect": {
        "redacted": true,
        "rule_ids": ["phone"],
        "output": "phone=[REDACTED] status=ok"
      }
    },
    {
      "id": "diagnostic-phone-count",
      "category": "keep",
      "input": "phone_count=3",
      "expect": {"redacted": false}
    },
    {
      "id": "boundary-phone-international",
      "category": "boundary",
      "input": "phone=+86-13800138000",
      "expect": {
        "redacted": true,
        "rule_ids": ["phone"],
        "output": "phone=[REDACTED]"
      }
    }
  ]
}
```

加载时会校验重复 ID、非法类别、矛盾期望，并要求三类样本各至少一例。开始
评测前还会校验所有期望规则都存在于当前规则版本，避免规则改名后把配置错误
误判成漏脱敏。

## 结果语义

| 结果 | 含义 |
| --- | --- |
| `hit` | 期望脱敏，实际发生变化，期望规则全部命中且没有额外规则命中 |
| `missed_redaction` | 期望脱敏，但没有变化、缺少期望规则，或输出与期望不一致 |
| `false_redaction` | 期望保留却发生变化，或在必须脱敏样本中额外命中其他规则 |
| `retained` | 期望保留，且输出与输入完全一致 |

摘要同时给出总数、四类计数、`failed` 总数，以及
`by_category` 下三类样本各自的计数。`failed` 等于漏脱敏数与误脱敏数之和。

报告中的关键字段：

- `rule_version`、`rule_digest`：本次使用的规则版本和内容摘要；
- `case_set_version`、`case_set_digest`：本次使用的样本版本和内容摘要；
- `history_run`：本次追加到历史后的运行序号；
- `rule_sources`：该样本实际命中的规则来源；
- `expected_rule_sources`：该样本期望的规则来源；
- `missing_rule_sources`：漏掉的期望规则来源；
- `unexpected_rule_sources`：额外误命中的规则来源。

## 评测历史

`evaluations.jsonl` 每行一条独立 JSON 记录。记录由以下字段绑定到规则版本
和实际规则内容：

```json
{
  "run": 12,
  "rule_version": "2026.11.1",
  "rule_digest": "835f04f21764202e",
  "case_set_version": "2026.11.1",
  "case_set_digest": "06c240df05f2d09e",
  "summary": {"total": 26, "failed": 0},
  "failed_case_ids": []
}
```

`run` 在每次追加时根据现有历史递增。`rule_digest` 是规则 JSON 的稳定
FNV-1a 摘要，因此同一版本号下的内容变化也能被历史识别。历史损坏或缺少版本
绑定时，评测会停止而不是继续追加。

## 新增规则版本

1. 更新规则文件中的 `version`，修改规则并同步 `source`；
2. 在样本中补充必须脱敏、应保留和边界案例；
3. 更新样本版本，并确保期望 `rule_ids` 与规则 ID 一致；
4. 运行 `go test ./...` 和 `go run ./cmd/rules-eval`；
5. 确认报告 `summary.failed` 为 `0` 后再上线，历史会保留本次绑定记录。
