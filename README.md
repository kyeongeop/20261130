# 20261130

Repository initialized for 20261130.

## 日志脱敏处理服务（嵌套结构脱敏）

面向 NDJSON 应用日志的脱敏工具：递归遍历每条 JSON 记录（含嵌套对象与数组），
按字段路径与值模式同时匹配敏感数据，输出紧凑 JSON，并保持原键顺序与 JSON 类型。

### 构建与运行

```sh
go build -o logmask .
./logmask < testdata/input.ndjson > masked.ndjson
go test ./...
```

程序从标准输入逐行读取日志，向标准输出逐行写出结果；空行和非 JSON 日志行原样透传。

### 脱敏规则

- 字段路径匹配：路径任一段命中敏感键即脱敏，键名归一化（忽略大小写、`_`、`-`）。
  例如 `email`、`access_token`、`Authorization`、`api-key` 等。
- 值模式匹配：非敏感键下也能识别邮箱、JWT（三段 base64url 且头部为 `eyJ`）、
  32 位以上 hex 密钥，以及 `Bearer `、`ghp_`、`xoxb-`、`AKIA`、`sk-` 等令牌前缀。
- 同一记录内相同原值复用同一掩码（`[REDACTED_EMAIL_n]` / `[REDACTED_TOKEN_n]`），
  序号按首次出现顺序分配，且每条记录独立计数。
- 仅脱敏字符串值；数字、布尔、`null` 保留原类型，键顺序与原记录一致。

### 约束

- 目标 Go 版本 1.24（见 `go.mod`）。
- 非测试代码仅导入 `bufio`、`encoding/json`、`os`；测试代码另用标准库 `testing`。
- 仅使用标准库与 `testdata/` 下的本地夹具。
