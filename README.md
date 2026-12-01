# 检测规则编排平台 - 命中原因解释

本模块为规则告警补充可审计的解释视图。解释在告警产生时固化为快照，之后规则升级不会改变旧告警。

## 解释内容

- 参与判断的字段
- 实际比较条件（例如 `equals "external"`、`matches /.../`）
- 命中位置附近的样本片段
- 告警产生时的最终优先级、规则 ID 和规则版本

解释中不会复制整条原始事件，只保留参与比较的字段样本。

## 使用方式

```go
alert, matched, err := ruleexplain.Evaluate(event, rule)
if err != nil || !matched {
    // 未命中或规则无效
}

store := ruleexplain.NewAlertStore("alerts.json")
if err := store.Append(alert); err != nil {
    // 告警写入失败
}

// 示例授权范围来自 testdata/viewer_scope.json。
view := ruleexplain.BuildView(alert, ruleexplain.Scope{
    Fields: []string{"source", "content", "ticket_tag"},
})
```

`BuildView` 只接收已存储的 `Alert`，不会接收当前规则，因此旧告警始终展示产生时的比较条件和优先级。

## 授权与原文保护

- 空授权范围默认隐藏全部样本。
- 授权字段精确匹配，支持 `*` 和 `cont*` 形式的前缀通配。
- 未授权字段仍显示字段名、比较条件和是否命中，但 `sample` 为空，并设置 `restricted: true`。
- 原始事件中未参与比较的字段不会进入解释或告警文件。
- 告警历史文件通过 `os.WriteFile` 以 `0600` 权限写入，并通过临时文件原子替换。

## 规则约束

- `rule.version` 必须填写，并在条件或优先级变化时更新。
- `rule.match` 支持 `all`（默认）和 `any`。
- 条件操作符支持 `equals`、`contains`、`prefix`、`suffix`、`regexp`、`exists`。
- 告警存储只追加，不接受重复告警 ID，防止历史解释被覆盖。

## 本地验证

夹具位于 `testdata/`，覆盖规则 v1/v2、事件样本和查看者授权范围。

```sh
go test ./...
```

实现仅使用 Go 1.24 与标准库 `regexp`、`encoding/json`、`os`；测试额外使用 Go 自带的 `testing` 包。
