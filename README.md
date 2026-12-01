# 20261130

## 检测规则编排平台 · 正负样本测试台

规则作者修改规则后无需等待真实流量，可在编辑页直接用本地样本验证。
单个 Go 服务进程，零第三方依赖，仅使用 Go 标准库（核心判定只依赖
`regexp`，持久化与接口只依赖 `encoding/json`、`os` 及必要的 `net/http` 等）。

### 功能

- 规则编辑：保存即递增规则版本（`version` 单调 +1），停用规则不参与匹配。
- 样本测试台：一次运行正向（positive）、反向（negative）、边界（boundary）三类样本。
- 三种判定：
  - `hit` 命中：结果符合样本期望。
  - `miss` 未命中：正向/边界样本未命中被测规则，或反向样本被被测规则误判。
  - `conflict` 冲突：样本被非预期的其他规则命中，或边界/正向样本命中多条规则形成竞争。
- 草稿测试：编辑页未保存的草稿可直接运行，不影响已保存规则；历史仍记录当前已保存版本。
- 测试历史：每次运行记录规则 ID、规则版本、是否草稿、规则快照与逐条结果，倒序保留最近 100 条。

### 运行

```bash
go run .
# 打开 http://localhost:8080
# 可选环境变量：DETRULE_ADDR=:8080 DETRULE_DATA=data/store.json
go test ./...
```

数据以单个 JSON 文件持久化（先写临时文件再原子重命名），首次启动自动写入种子规则与样本。

### HTTP 接口

- `GET/POST /api/rules`，`GET /api/rules/{id}`
- `GET/POST /api/samples`，`DELETE /api/samples/{id}`
- `POST /api/test-runs`：请求体 `{"draft": {...}}` 或 `{"ruleId": "...", "sampleIds": [...]}`
- `GET /api/test-runs`，`GET /api/test-runs/{id}`
