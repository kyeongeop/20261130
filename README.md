# 检测规则编译器

规则编排平台在保存检测规则时先编译、后发布：语法错误、字段类型不匹配、
变量引用错误和不可达条件都会在保存阶段暴露，并定位到具体行列；编译失败
时不会覆盖上一份可运行产物。

仅使用 Go 1.24 标准库（`regexp`、`encoding/json`、`os` 等），无外部依赖。

## 目录结构

- `dsl/`：词法分析、递归下降解析器和 AST。
- `compiler/`：schema 加载、类型检查、变量引用检查、常量折叠与不可达分析。
- `artifact/`：可运行编译产物 IR 的定义与 AST 降级。
- `store/`：草稿、版本化产物和上一份可运行备份，全部原子写入。
- `cmd/rulec/`：命令行入口。
- `fixtures/`：本地事件 schema 与合法/非法规则夹具。

## 规则语法

```
rule 名称 uses "schema 名称" {
  when 条件 {
    let 变量 = 表达式
    if 条件 { ... } else { ... }
    emit "告警消息"
    return
  }
}
```

- 字段引用固定写作 `event.字段名`，字段和类型由 schema JSON 声明。
- 支持数字、字符串、布尔字面量，`+ - * /`、比较运算、`and/or/not` 与 `in`。
- `in` 右侧为字符串集合，例如 `event.country in "US|SG|DE"`。
- 支持 `#` 与 `//` 注释。

## 编译检查

| 错误码 | 类别 | 说明 |
| --- | --- | --- |
| E100 | 语法 | 令牌、结构或括号错误，行列指向首个非法令牌 |
| E200 | 字段 | 引用了 schema 中不存在的事件字段 |
| E201 | 类型 | 运算数类型与运算符/消息要求不匹配 |
| E300 | 变量 | 引用未通过 `let` 声明的变量 |
| E301 | 变量 | 同一作用域重复声明或占用保留名 |
| E400 | 可达性 | 恒真/恒假条件、约束矛盾、`return` 后死代码 |
| E500 | schema | 缺少或找不到规则绑定的事件 schema |

不可达分析会对合取条件做常量折叠和约束推导，例如
`event.amount > 100 and event.amount < 50` 会被判定为无解条件。

## 保存与发布保证

- `rule.rule`：最近一次保存的草稿，无论编译是否成功都会写入。
- `compiled.json`：当前可运行产物，只在编译零错误时原子替换。
- `compiled.last-good.json`：发布新版本前保留的上一份可运行产物。
- `meta.json`：当前版本号与最近一次成功版本号。

写入采用同目录临时文件加 `rename`，中途崩溃也不会留下半份文件；
编译失败时 `compiled.json` 保持原样，运行时仍加载旧版本。

## 命令行

```sh
# 只编译并输出诊断，不改动存储
go run ./cmd/rulec compile -rule fixtures/rules/payment_rule.rule

# 保存草稿，编译成功才发布新版本
go run ./cmd/rulec save -rule fixtures/rules/payment_rule.rule -store data/rules

# 查看当前可运行版本
go run ./cmd/rulec status -store data/rules
```

加 `-json` 可输出结构化诊断，字段包含 `code`、`severity`、`message`、
`line`、`col`，便于前端直接定位编辑器行列。

## 测试

```sh
go test ./... -count=1
go vet ./...
```
