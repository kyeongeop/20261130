# 漏洞分诊工作台

将三种本地漏洞通告导入统一案件库：OSV JSON 批次、NVD CVE API 2.0
JSON、中文厂商 CSV。导入器生成统一的 Package URL、OSV 风格受影响
范围、引用与严重度，并在 `advisories.raw_record` 中保留每条原始记录。

技术栈：Python 3.12、FastAPI、SQLite、pytest。

## 数据源映射

| 源名 | 输入格式 | 案件标识 |
| --- | --- | --- |
| `osv` | OSV JSON 数组或单个对象 | CVE 或 OSV/GHSA ID |
| `nvd` | NVD CVE API 2.0 JSON | `cve.id` |
| `vendor_csv` | 中文表头扁平 CSV，多行按 `advisory_id` 聚合 | CVE 或 `advisory_id` |

统一字段包括：

- 包标识：版本无关的 purl，例如 `pkg:npm/ws`。
- 受影响范围：OSV `introduced` / `fixed` / `last_affected` 事件，
  同时保留来源约束字符串。
- 引用：ADVISORY / FIX / ARTICLE / WEB，案件详情按 URL 去重。
- 严重度：`NONE/LOW/MEDIUM/HIGH/CRITICAL/UNKNOWN`，支持中英文标签、
  CVSS v3.0/v3.1 向量评分，案件取关联通告中的最高严重度。
- 原始记录：每条通告保存原始 JSON 或 CSV 行，并写入 SHA-256 内容指纹。

## 幂等与跨源合并

- `(source, source_uid)` 唯一：同一文件重复导入只记录 `skipped`。
- 内容指纹变化时原地更新通告，不新建案件。
- 有 CVE 的通告按 CVE 跨源合并；无 CVE 的通告按源内标识独立立案。
- 每次导入写入 `import_runs`，保留 created / updated / skipped 统计。

## 本地运行

```bash
uv venv --python 3.12 .venv
uv pip install --python .venv/bin/python -e ".[dev]"

.venv/bin/python -m app.cli --db data/workbench.db \
  osv tests/fixtures/osv_advisories.json
.venv/bin/python -m app.cli --db data/workbench.db \
  nvd tests/fixtures/nvd_feed.json
.venv/bin/python -m app.cli --db data/workbench.db \
  vendor_csv tests/fixtures/vendor_advisories.csv

VULN_DB_PATH=data/workbench.db \
  .venv/bin/uvicorn app.main:app --reload
```

## HTTP API

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/health` | 健康检查 |
| GET | `/sources` | 已注册源 |
| POST | `/imports` | `{"source": "osv", "file_path": "..."}` |
| GET | `/imports` | 导入批次历史 |
| GET | `/cases?severity=HIGH&limit=50&offset=0` | 案件列表 |
| GET | `/cases/{id}` | 案件详情与聚合数据 |
| GET | `/advisories/{id}` | 单条通告及原始记录 |

## 测试

```bash
.venv/bin/python -m pytest
```

测试语料位于 `tests/fixtures/`。
