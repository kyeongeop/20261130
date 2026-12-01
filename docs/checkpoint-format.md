# 检查点格式

检查点文件固定为 `<checkpoint_dir>/lab_checkpoint.json`，使用稳定键序的
JSON 书写，便于人工阅读与脚本处理。写入采用“临时文件 + 原子 rename”，
因此任意时刻要么是上一份完整检查点，要么是新一份完整检查点，不会出现
半截文件。

## 顶层字段

| 字段 | 类型 | 含义 |
| --- | --- | --- |
| `schema_version` | string | 格式版本，当前为 `"1"` |
| `fuzzer_binary` | string | 本轮使用的 fuzzer 绝对路径 |
| `corpus_dir` | string | 工作语料目录 |
| `artifacts_dir` | string | 复现产物目录 |
| `completed_rounds` | uint | 已完成轮次（等于 `rounds` 长度） |
| `total_executions` | uint | 跨轮累计执行数 |
| `total_new_units` | uint | 跨轮累计新增单元 |
| `total_artifacts` | uint | 跨轮累计产物数 |
| `updated_unix_sec` | int | 最近提交的 Unix 秒级时间戳 |
| `rounds` | array | 每轮一条，append-only 历史 |

## round 记录

| 字段 | 含义 |
| --- | --- |
| `round` | 从 1 开始的轮次序号 |
| `stop_reason` | 见 `stop-reasons.md` 的稳定字符串 |
| `started_unix_sec` / `ended_unix_sec` | 起止时间戳 |
| `wall_time_sec` | 本轮实际墙钟秒数 |
| `exit_code` | 归一化后的子进程退出码 |
| `stats` | 解析自 libFuzzer 的计数器快照 |
| `artifacts` | 本轮产物 `{path, kind}` 列表 |

`stats` 包含：`executions`、`corpus_entries`、`corpus_bytes`、
`feature_edges`（`ft:`）、`coverage_edges`（`cov:`）、`rss_mb`、
`exec_per_sec`、`new_units_added`、`peak_rss_mb`。

## 示例

```json
{
  "schema_version": "1",
  "fuzzer_binary": "/abs/path/build/clang/state_machine",
  "corpus_dir": "/abs/path/work/corpus",
  "artifacts_dir": "/abs/path/work/artifacts",
  "completed_rounds": 1,
  "total_executions": 1360070,
  "total_new_units": 0,
  "total_artifacts": 0,
  "updated_unix_sec": 1796094013,
  "rounds": [
    {
      "round": 1,
      "stop_reason": "coverage_stall",
      "started_unix_sec": 1796094011,
      "ended_unix_sec": 1796094013,
      "wall_time_sec": 2,
      "exit_code": 72,
      "stats": {
        "executions": 1360070,
        "corpus_entries": 41,
        "corpus_bytes": 2680,
        "feature_edges": 74,
        "coverage_edges": 11,
        "rss_mb": 273,
        "exec_per_sec": 1360070,
        "new_units_added": 0,
        "peak_rss_mb": 0
      },
      "artifacts": []
    }
  ]
}
```

## 续跑语义

监控器启动时若发现检查点存在，则加载它并把 `completed_rounds` 作为下一轮
序号起点；工作语料目录原样重放，因此上一轮学到的覆盖会被继承。每轮预算
独立重置（时间、执行数、停滞窗口等都重新计算），而累计统计与轮次历史持续
累加。崩溃轮次会在检查点登记产物后暂停，修复或确认后重跑即可继续后续轮次。
