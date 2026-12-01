# 20261130

Repository initialized for 20261130.

## 漏洞分诊工作台 - 批量分诊预览

按产品、包、严重度筛选案件,批量修改负责人或例外状态。提交前预览
案件数、逐字段变化与冲突;提交后生成可撤销的变更批次。每个案件的
写入是带版本校验的原子操作,部分失败不会留下同一案件两个负责人。

技术栈:Python 3.12、FastAPI、SQLite、pytest。

### 环境准备

```bash
python3.12 -m venv .venv
.venv/bin/pip install -r requirements.txt
```

### 运行

```bash
.venv/bin/uvicorn app.main:app --reload
```

启动后访问 http://127.0.0.1:8000/docs 查看交互式 API 文档。
首次启动自动建表并写入演示案件(SQLite 文件位于 `data/triage.db`)。

### 测试

```bash
.venv/bin/python -m pytest
```

### 批量分诊向导流程

1. `POST /bulk-triage/preview` — 传入筛选条件与目标字段,返回匹配案件数、
   逐字段变化、冲突列表和每个案件的版本快照。
2. `POST /bulk-triage/commit` — 携带预览返回的 `expected_versions` 提交;
   版本过期或冲突的案件整体跳过,其余案件原子写入并记录到变更批次。
3. `POST /batches/{batch_id}/undo` — 撤销整个批次,把各字段恢复到变更前
   的值;已被后续修改的案件自动跳过并标记冲突。

### 目录结构

- `app/db.py` — SQLite 连接、建表与演示数据
- `app/schemas.py` — 请求/响应模型
- `app/service.py` — 预览、提交、撤销核心逻辑
- `app/main.py` — FastAPI 入口与路由
- `tests/` — pytest 测试(服务层 + API 层)
