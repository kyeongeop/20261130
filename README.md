# logmask

单行 JSON 日志脱敏服务，提供流式和批量两个入口。两种模式使用同一个
`*logmask.Masker`，因此字段规则和值规则完全一致。

## 快速开始

```bash
# 实时流：stdin -> stdout，坏记录写入 stderr 的 JSON Lines 审计流
tail -f app.log | go run ./cmd/logmask

# 历史文件：坏行原样保留在 output.log，同时生成带原始行号的坏行报告
go run ./cmd/logmask -batch old.log -output masked.log -bad rejected.jsonl

# 测试
go test ./...
```

## 流式入口

```go
masker := logmask.NewDefaultMasker()
result, err := logmask.ProcessStream(input, output, masker, func(bad logmask.BadLine) {
	// bad.Line 是输入中的 1 基物理行号；bad.Raw 是原始记录。
})
```

- 每条成功解析的记录完成脱敏后立即写出并刷新，适合长连接。
- 单条记录解析或脱敏失败只会增加 `Failed`，随后继续读取连接。
- 失败记录不会写入主输出，避免未经脱敏的内容进入下游；错误通过回调报告。
- 空行原样透传。
- 使用 `bufio.Reader.ReadBytes` 按物理行读取，不受 `bufio.Scanner` 默认
  64 KiB 单行上限影响；超长行失败也不会中断后续记录。

## 批量入口

```go
result, err := logmask.ProcessBatch(input, output, masker)
// result.BadLines[i].Line   原始物理行号
// result.BadLines[i].Raw    原始坏行
// result.BadLines[i].Reason 解析失败原因
```

批处理会继续处理后续记录。好行输出为紧凑 JSON，坏行和空行按原位置、原内容
写回输出；`BadLines` 额外保留每个坏行的原始行号和内容。也可以直接处理文件：

```go
result, err := logmask.ProcessBatchFiles("old.log", "masked.log", masker)
```

输入和输出路径相同时会返回错误，避免覆盖源文件。单条坏记录不是函数错误；
只有 I/O 错误才会让两个处理函数提前返回。

## 默认规则

字段名按大小写不敏感、忽略分隔符的方式匹配，并支持 `user_email` 这类后缀：

| 类别 | 字段示例 |
| --- | --- |
| `EMAIL` | `email`, `email_address`, `mail` |
| `PHONE` | `phone`, `mobile`, `telephone` |
| `ID_CARD` | `id_card`, `identity_number`, `ssn` |
| `BANK_CARD` | `bank_card`, `card_number`, `credit_card` |
| `TOKEN` | `token`, `access_token`, `api_key`, `authorization`, `session_id` |
| `SECRET` | `password`, `passwd`, `secret`, `private_key`, `cookie` |

命中字段时整个值替换为 `[REDACTED_<CATEGORY>]`。普通字符串值还会识别邮箱、
Bearer/JWT/常见令牌、手机号、身份证号和银行卡号。对象原有键顺序和 JSON
类型保持不变；敏感字段下的数字也会替换为字符串占位符。

自定义规则仍由两个入口共享：

```go
masker, err := logmask.NewMasker(logmask.RuleSet{
	Fields: []logmask.FieldRule{
		{Name: "access_code", Category: "ACCESS_CODE"},
	},
	Values: []logmask.ValueRule{
		{Pattern: `\bEMP-[0-9]{6}\b`, Category: "EMPLOYEE_ID"},
	},
})
```

## CLI

- 不传 `-batch`：流式读取 stdin。
- `-batch FILE`：批量读取历史文件。
- `-output FILE`：主输出写文件，缺省为 stdout。
- `-bad FILE`：坏记录审计写文件；缺省为 stderr。
- `-quiet`：关闭结束统计。

坏记录审计为 JSON Lines，例如：

```json
{"line":2,"raw":"not json","reason":"logmask: invalid JSON: ..."}
```
