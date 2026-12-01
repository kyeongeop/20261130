# 20261130

Repository initialized for 20261130.

## logmask — 日志脱敏处理服务（大文件性能保护）

面向数 GB 历史日志的流式脱敏，目标是把峰值内存与处理总量都限制在配置
范围内，并且任何失败都不会留下看似完整的同名输出。

### 保护机制

- 分块读取：单个固定大小读缓冲（`chunk_size`，默认 64 KiB）+ 手动切行，
  不使用会把整行载入内存的 `bufio.Scanner`/`ReadString`。
- 单行长度上限：超过 `max_line_bytes`（默认 1 MiB）的行只保留前 N 字节用于
  判定，剩余部分直接排空（drain），内存不会随行长增长；该行被跳过并在报告中
  记录 `reason`、起始 `offset` 与 `length`。
- 总吞吐上限：累计读取达到 `max_total_bytes`（默认 10 GiB）后停止，文件剩余
  区域以一条 `total_throughput_exceeded` 跳过记录标注位置与长度；限制只在行
  边界生效，不会写出半行。
- 增量写出 + 原子提交：输出先写到同目录临时文件（`.name.tmp-PID`），逐行
  `bufio.Writer` 增量写出，成功时 `fsync` 后 `rename` 覆盖；任何错误或未提交
  关闭都会删除临时文件，已有的同名结果保持原样。
- 脱敏规则：JSON 行按敏感键（password、token、api_key、idcard 等，大小写与
  `_`/`-` 不敏感）整体掩码；文本行掩码邮箱、11 位手机号（保留前 3 后 4）、
  15–19 位身份证/银行卡号（保留前 4 后 4）。

### 用法

```
go build ./...
go run ./cmd/logmask -in input.log -out output.log \
  -config config.json -report report.json
```

配置文件字段（均为可选，零值走默认）：

```json
{
  "chunk_size": 65536,
  "max_line_bytes": 1048576,
  "max_total_bytes": 10737418240,
  "write_buffer_size": 65536,
  "mask_json": true,
  "mask_text": true,
  "sensitive_keys": ["password", "token"],
  "report_path": "report.json"
}
```

### 约束与验证

- Go 1.24；非测试代码仅导入 `bufio`、`encoding/json`、`os`（测试另用
  `testing`），无第三方依赖、无网络。
- 干净目录验证：`go build ./... && go test ./... -count=1` 一次通过，
  `go test -race ./...` 通过，语句覆盖率约 87%。
