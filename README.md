# 漏洞分诊工作台：多别名案件合并

面向漏洞分诊场景的轻量工作台。同一漏洞在不同数据库使用不同编号时，系统通过
规范化别名生成合并建议；只有人工核验来源描述与证据并明确确认后才执行合并。
合并后可随时拆分，来源案件原有的评论、负责人和来源证据保持原样恢复。

技术栈：Python 3.12、FastAPI、SQLite、pytest。无 Redis、消息队列或外部账号服务。

## 运行

```bash
uv sync --extra test
uv run python -m app.seed
uv run uvicorn app.main:app --reload --port 8000
```

打开 <http://127.0.0.1:8000>。API 文档位于
<http://127.0.0.1:8000/docs>。默认数据库为 `data/triage.db`，可用
`TRIAGE_DB_PATH` 覆盖。

```bash
TRIAGE_DB_PATH=/tmp/triage.db uv run python -m app.seed
TRIAGE_DB_PATH=/tmp/triage.db uv run uvicorn app.main:app
```

## 测试

```bash
uv run pytest
```

测试使用临时 SQLite 文件，覆盖别名建议、人工确认限制、来源描述差异/证据、
合并后别名继续传递，以及拆分恢复评论与负责人。

## 核心约束

- 来源记录始终归属于其原始案件；合并只设置 `cases.merged_into_id` 归属链。
- 评论写入原始案件，负责人以指派历史表记录；合并不会搬迁或覆盖这些数据。
- 拆分解除归属并撤销对应合并审计记录，因此历史评论与负责人自然恢复。
- 别名比较使用大写、去多余空白的规范化值；命中只生成 `pending` 建议。
- 合并与拆分 API 都要求 `confirm=true` 和操作人，未确认请求返回 `400`。
- 合并后别名集合取整个归属组，新的共享别名会继续指向当前主案件。

## 主要 API

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `GET` | `/api/cases` | 未合并案件列表 |
| `POST` | `/api/cases` | 创建案件及首个来源记录 |
| `GET` | `/api/cases/{id}` | 聚合详情：成员、来源差异、证据、评论、指派、审计 |
| `POST` | `/api/cases/{id}/source-records` | 追加来源并触发别名建议 |
| `POST` | `/api/cases/{id}/source-records/{record_id}/aliases` | 为来源追加别名 |
| `GET` | `/api/merge-suggestions` | 待人工确认的合并建议 |
| `GET` | `/api/merge-suggestions/{id}` | 建议双方的来源描述、差异与证据 |
| `POST` | `/api/merge-suggestions/{id}/confirm` | 人工确认建议并合并 |
| `POST` | `/api/merge-suggestions/{id}/reject` | 拒绝建议 |
| `POST` | `/api/cases/merge` | 不经建议直接人工合并所选案件 |
| `POST` | `/api/cases/{id}/split` | 拆分所选成员并恢复其历史 |
| `POST` | `/api/merges/{id}/undo` | 按合并审计记录撤销合并 |

人工合并示例：

```json
{
  "primary_case_id": 1,
  "merged_case_ids": [2],
  "confirmed_by": "reviewer",
  "confirm": true,
  "note": "两个来源描述指向同一组件与触发路径"
}
```

拆分示例：

```json
{
  "case_ids": [2],
  "confirmed_by": "reviewer",
  "confirm": true,
  "note": "来源报告的受影响版本不同"
}
```
