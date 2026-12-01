# 检测规则编排：变量配置档案

同一份检测规则可以通过 `${变量名}` 引用路径、域名、端口等环境差异。变量
档案按环境覆盖值，并在规则渲染前完成类型、正则约束和缺值检查。

## 变量档案

```json
{
  "name": "collector",
  "variables": [
    {
      "name": "base_path",
      "type": "path",
      "default": "/var/lib/collector",
      "environments": {
        "test": "/tmp/collector",
        "office": "D:/collector",
        "isolated": "/opt/collector"
      }
    },
    {
      "name": "endpoint",
      "type": "url",
      "pattern": "^https://",
      "default": "https://collector.internal",
      "environments": {
        "test": "https://test.example.com",
        "office": "https://office.example.com"
      }
    },
    {
      "name": "api_token",
      "type": "string",
      "sensitive": true,
      "environments": {
        "test": "test-secret",
        "office": "office-secret",
        "isolated": "isolated-secret"
      }
    }
  ]
}
```

支持的类型为 `string`、`number`、`bool`、`path` 和 `url`。`path` 必须是非空
字符串，`url` 必须包含协议和主机名；所有字符串类型都可以附加 `pattern`
正则约束。环境值优先于 `default`，显式写 `null` 视为该环境缺值，不会回退。

解析时会校验所有已声明的值。解析某个环境时，如果某变量既没有该环境覆盖值，
也没有默认值，则立即返回 `variables.ErrMissingValue`，不会产生半成品规则：

```go
profile, err := variables.LoadProfile("profile.json")
if err != nil {
    // 结构、类型或正则约束错误
}

rule := rules.Rule{
    ID:        "probe",
    Condition: `request.url == "${endpoint}${base_path}"`,
}

testRule, err := rule.RenderForEnvironment(profile, "test")
if err != nil {
    // 缺值阻断，或规则引用了未声明的变量
}
```

`profile.ResolveDetailed(environment)` 还会返回每个值的来源
（`environment` 或 `default`），便于审计。

## 规则包导出

`rulepack.Build` 的零值选项只导出规则，不包含任何变量。包含变量时，带
`sensitive: true` 的值默认以 `{"redacted": true}` 代替；只有显式设置
`IncludeSensitiveValues` 才写入原值。

```go
pkg, err := rulepack.Build(rule, profile, rulepack.Options{
    IncludeVariables: true,
})

// 或将规则包写入文件。文件权限为 0600。
err = rulepack.ExportFile("rulepack.json", rule, profile, rulepack.Options{
    IncludeVariables: true,
})
```

默认导出：

```go
rulepack.Options{} // 不包含 variables
```

显式导出敏感值：

```go
rulepack.Options{
    IncludeVariables:       true,
    IncludeSensitiveValues: true,
}
```

即使 `IncludeSensitiveValues` 为 `true`，未开启 `IncludeVariables` 时也不会
导出变量。

## 测试

```sh
go test ./...
```

测试不依赖外部数据库或网络。
