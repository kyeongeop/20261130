# 漏洞分诊工作台：负责人自动建议

本仓库实现漏洞分诊工作台的负责人建议入口。服务使用 Python 3.12、FastAPI
和 SQLite，测试统一使用 pytest，示例导入数据位于 `fixtures/`。

## 能力

- 根据漏洞案件所属团队、受影响包、仓库，以及最近维护记录排序负责人。
- 返回主建议、可读理由和最多 3 名备选人。
- 维护记录按 120 天半衰期计算时效，修复、发布、提交、评审使用不同权重。
- 人工覆盖单独持久化；后续导入只刷新案件和自动建议，不会改回人工指派。
- 导入可重复执行，人员、仓库、维护记录和案件均按稳定键更新。

有效负责人优先级为：人工覆盖 > 自动建议 > 导入时携带的负责人。

## 运行

```bash
uv venv --python 3.12 .venv
uv pip install --python .venv/bin/python -e '.[test]'
.venv/bin/uvicorn app.main:app --reload
```

默认数据库为 `data/triage.db`，可通过 `TRIAGE_DB_PATH` 指定其他路径。
接口文档启动后位于 `http://127.0.0.1:8000/docs`。

导入仓库 fixture：

```bash
curl -X POST http://127.0.0.1:8000/api/import \
  -H 'Content-Type: application/json' \
  --data-binary @fixtures/triage_import.json
```

## API

- `POST /api/import`：导入人员、仓库、维护记录和案件。
- `GET /api/cases`：列出案件及当前建议、有效负责人。
- `GET /api/cases/{case_id}`：读取单个案件。
- `GET /api/cases/{case_id}/suggestion`：实时计算建议、理由和备选人。
- `PUT /api/cases/{case_id}/assignee`：人工覆盖负责人。
- `DELETE /api/cases/{case_id}/assignee`：清除人工覆盖，恢复自动建议。
- `GET /health`：健康检查。

人工覆盖示例：

```bash
curl -X PUT http://127.0.0.1:8000/api/cases/CVE-2026-1001/assignee \
  -H 'Content-Type: application/json' \
  -d '{"assignee_id":"bob","reason":"正在处理同一上游依赖升级","overridden_by":"triage-lead"}'
```

再执行一次导入后，`effective_assignee_id` 仍是 `bob`；建议接口仍会返回最新
自动候选，便于在有新维护证据时人工复核。

## 评分

候选人必须属于案件所属团队，或具有该包/仓库的维护记录。基础分包括：

- 同团队：35 分。
- 同包维护：每条记录按时效和动作类型计分，最高 45 分。
- 同仓库维护：每条记录按时效和动作类型计分，最高 30 分。
- 同时命中同包和同仓库：最高 15 分。

同分时按人员 ID 稳定排序，避免重复导入造成负责人无序变化。

## 测试

```bash
.venv/bin/pytest
```

测试数据位于 `fixtures/triage_import.json`，覆盖建议排序、理由/备选人、
重复导入、人工覆盖保留以及清除覆盖后恢复自动建议。
