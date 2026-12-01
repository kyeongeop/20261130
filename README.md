# 检测规则编排平台 - 旧规则迁移

把已下线的旧检测规则批量迁移到新平台规则格式。迁移器只使用 Go 1.24
标准库（`regexp`、`encoding/json`、`os` 等），无外部依赖；同一份输入
重复迁移始终产生字节一致的结果，无法自动处理的规则进入人工清单而不是
被静默丢弃。

## 新平台规则格式

每条规则是一个扁平条件列表，配合单一组合模式和数值优先级：

```json
{
  "id": "credential-leak",
  "version": "2026.11.30-1",
  "name": "外发凭据泄露",
  "priority": 80,
  "match": "all",
  "conditions": [
    { "field": "source", "operator": "equals", "value": "external" }
  ]
}
```

- `match` 只支持 `all`（默认）或 `any`。
- 条件操作符支持 `equals`、`contains`、`prefix`、`suffix`、`regexp`、`exists`。
- 旧规则缺少 `version` 时使用固定占位版本 `legacy-migration-1`，便于发布前统一改号。

## 自动迁移的内容

- 常见字段：`id`、`name`、`version` 原样保留，描述类不支持字段不进入新规则。
- 操作符别名归一化，例如 `eq/==` → `equals`、`starts_with` → `prefix`、
  `regex/matches` → `regexp`、`present` → `exists`。
- 组合条件：旧格式的 `and/or` 归一为 `all/any`；整棵条件树使用同一逻辑时
  递归展开为扁平条件，并保留原有条件顺序。
- 优先级：数值 `priority` 直接沿用（限定 0-100）；否则按 `severity`
  映射（critical=100、high=80、medium=50、low=20、info=10）。
- 正则条件在迁移阶段用 `regexp.Compile` 预校验，非法正则不产出坏规则。

## 人工处理清单

无法安全自动转换的规则写入报告的 `manual` 数组，每条带稳定原因码：

| 代码 | 含义 |
| --- | --- |
| M001 | 缺少规则 ID |
| M002 | 规则 ID 重复 |
| M003 | 旧系统中已停用 |
| M004 | 没有任何过滤条件 |
| M005 | 条件树混合 and/or，无法用单一 match 表达 |
| M006 | 未知操作符或新平台无等价操作符（如 `ne`、`gt`） |
| M007 | 不支持的组合逻辑 |
| M008 | 正则表达式无法编译 |
| M009 | 条件缺少字段名 |
| M010 | 缺少 priority 且 severity 缺失，或优先级越界 |
| M011 | 无法识别的 severity |
| M012 | exists 条件误带比较值 |

## 确定性保证

- 迁移规则按输入顺序输出，人工清单按 `rule_id`、`code` 排序。
- 条件顺序、字段顺序固定，JSON 使用统一缩进并以换行结尾。
- 输出通过同目录临时文件加 `rename` 原子替换，权限 `0600`。

## 命令行

```sh
# 报告打印到标准输出
go run ./cmd/rulemig -in testdata/legacy_rules.json

# 同时写出迁移报告与可导入的新平台规则
go run ./cmd/rulemig \
  -in testdata/legacy_rules.json \
  -report data/migration-report.json \
  -out data/platform-rules.json
```

## 测试

```sh
go test ./... -count=1
go vet ./...
```

夹具 `testdata/legacy_rules.json` 覆盖别名归一、嵌套同构条件、混合逻辑、
未知/取反操作符、非法正则、缺失优先级、停用与重复 ID 等场景。
