# 检测规则编排平台：样本脱敏共享

规则团队共享检测样本前，先经过本地文件导出流程完成脱敏，并在导出前后分别运行同一套
检测规则。只有脱敏样本的规则命中结果与原样本一致（或与样本声明的预期结果一致）时才视为
通过；否则导出报告标记 `failed`，并明确提示“语义已变化”。

实现只使用 Go 1.24 标准库，核心依赖 `regexp`、`encoding/json`、`os`；不连接云服务，
样本、策略、规则和报告全部落在仓库内文件。

## 快速开始

```bash
go run ./cmd/sampleshare export \
  -policy examples/policy.json \
  -input examples/samples.json \
  -rules examples/rules.json \
  -output out/shared-samples.json \
  -report out/desensitization-report.json
```

也可以使用位置参数：

```bash
go run ./cmd/sampleshare export \
  examples/policy.json examples/samples.json \
  out/shared-samples.json out/desensitization-report.json
```

只检查、不写样本：

```bash
go run ./cmd/sampleshare check \
  -policy examples/policy.json \
  -input examples/samples.json \
  -rules examples/rules.json
```

退出码：

- `0`：全部样本通过规则验证；
- `1`：策略、规则或文件读写错误；
- `2`：脱敏后规则语义发生变化。此时样本和报告仍会写出，便于定位和调整策略。

## 文件格式

### 脱敏策略

```json
{
  "version": 1,
  "field_replacements": [
    {"id": "email", "path": "actor.email", "replacement": "[EMAIL]"},
    {"id": "ip", "paths": ["network.source_ip", "network.dest_ip"], "replacement": "[IP]"}
  ],
  "token_masks": [
    {"id": "auth", "path": "auth.token", "keep_prefix": 3, "keep_suffix": 2},
    {
      "id": "message",
      "path": "event.message",
      "pattern": "(?i)(?:token|api_key)=([A-Za-z0-9._-]{6,})",
      "keep_prefix": 2,
      "keep_suffix": 2
    }
  ],
  "context_exceptions": [
    {
      "id": "docs-domain",
      "path": "actor.email",
      "pattern": "@example\\.(com|test)$",
      "reason": "文档示例域名不是用户数据"
    }
  ]
}
```

- `field_replacements`：按 JSON 路径替换字段值，`replacement` 可以是任意 JSON 值。
- `token_masks`：对令牌做局部掩码。配置了 `path`/`paths` 但没有 `pattern` 时掩码整个
  字符串；没有路径也没有正则时，对全部字符串应用内置 Bearer/JWT/API Key 等模式。
- `context_exceptions`：默认 `scope: "field"`，满足条件时保护整个字段；`scope: "match"`
  只保护正则命中的片段。`when` 中的条件必须全部成立，条件字段使用原样本求值。

也支持把三类动作写成 `steps` 数组，用 `type` 区分
`field_replace`、`token_mask`、`context_exception`；字段名可简写为 `field`。

路径支持点号、方括号和 JSON Pointer：

```text
actor.email
events[0].token
events.*.token
/actor/email
```

`*` 可匹配对象或数组的任意子项；数组也支持 `events.0.token` 写法。

### 样本与规则

```json
{
  "rules": [
    {
      "id": "login-failure",
      "matchers": [
        {"path": "event.message", "op": "contains", "value": "login failed"}
      ]
    }
  ],
  "samples": [
    {
      "id": "prod-login",
      "rule_id": "login-failure",
      "expected_match": true,
      "data": {
        "actor": {"email": "alice@corp.example"},
        "auth": {"token": "tok_live_abcdef"},
        "event": {"env": "prod", "message": "login failed token=prod-abcdef"}
      }
    }
  ]
}
```

规则支持 `all`（默认）和 `any` 两种聚合方式。匹配算子包括：

```text
equals, not_equals, contains, not_contains,
regex, not_regex, exists, not_exists,
in, not_in, prefix, suffix, gt, gte, lt, lte, length
```

样本可以省略 `data`，直接把事件字段放在顶层；`name`/`rule`/`expected` 也可作为
`id`/`rule_id`/`expected_match` 的别名。若样本未写 `expected_match`，则要求脱敏前后
命中结果一致；若写了 `expected_match`，脱敏前后都必须等于该预期值。

## 脱敏报告

报告写入 `-report` 指定文件，默认是输出文件的 `*.report.json`。报告只记录规则 ID、
字段路径、计数、异常原因和规则命中结果，不写入原值，避免报告本身成为数据泄漏渠道。

```json
{
  "version": 1,
  "status": "passed",
  "semantics_changed": false,
  "summary": {
    "samples": 1,
    "passed": 1,
    "failed": 0,
    "field_replacements": 1,
    "tokens_masked": 2,
    "exceptions_applied": 1,
    "semantic_changes": 0,
    "rules_tested": 1
  },
  "samples": [
    {
      "id": "prod-login",
      "status": "passed",
      "semantics_changed": false,
      "rule_tests": [
        {"rule_id": "login-failure", "expected": true, "before": true, "after": true, "passed": true}
      ]
    }
  ]
}
```

语义变化时：

- 报告 `status` 为 `failed`，对应样本 `semantics_changed: true`；
- 样本 `message` 包含“语义已变化（semantic change）”；
- CLI 退出码为 `2`，库调用可通过 `errors.Is(err, desensitize.ErrSemanticChanged)` 判断。

## 安全说明

- 输出样本和报告以 `0600` 权限写入，避免同机其他用户直接读取。
- 报告不包含原值、替换前的令牌或例外匹配文本。
- 导出失败仍会写出脱敏样本和报告，但调用方必须检查 `status`/退出码，不能把失败结果
  当作可共享样本。
- 策略仍可能遗漏敏感字段；上线前应结合规则测试和人工抽样复核。

## Go API

平台其他模块可以直接调用：

```go
result, err := desensitize.Export(policy, samples, rules)
if errors.Is(err, desensitize.ErrSemanticChanged) {
    // result.Report.Status == "failed"，仍可读取逐样本诊断信息
}
```

文件导出入口为 `desensitize.ExportFiles(desensitize.FileOptions{...})`，它负责加载策略/
样本/规则、写入脱敏样本和报告，并在语义变化时返回 `ErrSemanticChanged`。底层
`desensitize.EvaluateRule`、`desensitize.EvaluateMatcher` 可用于平台已有规则求值器对拍。

## 开发与测试

```bash
gofmt -w .
go test ./...
go vet ./...
```

代码按职责拆分：

```text
types.go        公共数据结构
path.go         JSON 路径解析与遍历
policy.go       策略编译与校验
mask.go         令牌掩码
exception.go    上下文例外
transform.go    单样本脱敏流水线
rules.go        检测规则求值
export.go       导出、语义回归和文件报告
cmd/sampleshare CLI 入口
examples/       可直接运行的策略、规则和样本
```
