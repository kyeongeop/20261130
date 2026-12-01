# 20261130

Repository initialized for 20261130.

## 日志脱敏处理服务

单个 Go 服务进程（仅标准库，Go 1.24），按 `rules.json` 中的正则规则对日志脱敏。

### 一次性脱敏

```sh
go run . -log sample.log -out masked.log
```

### 脱敏预演（只读）

启动服务后访问 `/preview`，业务方无需下载整份日志即可查看脱敏效果：

```sh
PREVIEW_TOKEN=your-token go run . -addr :8080 -log sample.log
curl -H 'Authorization: Bearer your-token' 'http://localhost:8080/preview?rule=phone&n=20'
```

- 仅支持 `GET`/`HEAD`，其它方法返回 405（只读）。
- 访问受 `PREVIEW_TOKEN` 权限控制：支持 `Authorization: Bearer <token>` 或 `?token=`；未设置 `PREVIEW_TOKEN` 时拒绝一切访问。
- 仅流式抽取日志头部少量样本（`n` 参数，默认 20、上限 100），不加载整份日志。
- 响应包含每条样本的脱敏前后内容、命中规则及替换次数、替换总数；`?rule=<规则名>` 可按规则筛选。
- `Accept: text/html` 时返回简单预演页，否则返回 JSON。

### 测试

```sh
go test ./...
```
