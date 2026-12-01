# 覆盖率预算模糊测试实验室 (Coverage Budget Fuzzing Lab)

基于 C++20 / CMake / libFuzzer / ASan / UBSan 的本地模糊测试实验室，围绕
“每轮覆盖率预算”构建。监控器 (`coverage-budget-supervisor`) 以独立进程驱动
libFuzzer，在达到任一预算阈值时安全停止，完整保留停止原因、统计、崩溃/OOM
复现样本与工作语料，并通过检查点在下一轮无缝继续。

## 能力概览

每轮可独立配置的预算（全部可选，至少设置一项）：

| 预算 | 配置字段 | 执行方 | 停止原因 |
| --- | --- | --- | --- |
| 运行时间 | `max_total_time_sec` | libFuzzer + 监控器兜底 | `time_budget` |
| 执行数 | `max_executions` | libFuzzer (`-runs`) | `execution_budget` |
| 内存 (RSS) | `rss_limit_mb` | libFuzzer (`-rss_limit_mb`) | `memory_budget` |
| 覆盖增量停滞 | `coverage_stall_sec` | 监控器（特征边停滞计时） | `coverage_stall` |
| 单输入超时 | `input_timeout_sec` | libFuzzer (`-timeout`) | `input_timeout` |
| 外部信号 | SIGINT / SIGTERM | 监控器 | `signaled` |

任一阈值触发后，监控器先发 `SIGTERM` 请求 libFuzzer 优雅退出（宽限期内
复用其落盘逻辑），未退出再升级 `SIGKILL`。崩溃 (`crash`)、OOM (`oom`)、
超时 (`timeout`) 等复现文件由 libFuzzer 写入 artifacts 目录，并登记进检查点。

## 目录结构

```
src/          监控器与配套库（零外部依赖，仅系统基础库）
fuzzers/      被测模糊目标（含可触发 ASan 的解析器、停滞演示、OOM 演示）
tests/        单元测试与端到端预算测试
config/       预算配置示例
seeds/        种子语料
CMakeLists.txt / CMakePresets.json
```

## 工具链

libFuzzer 随 clang 发布。本仓库的预设默认使用本地前缀
`$HOME/.local/llvm21/usr/lib/llvm-21` 下的 clang 21（无需 root，解压 deb
即可）。若系统已安装 clang，可改用 `clang-system` 预设，或手动
`CC=clang CXX=clang++`。GCC 不提供 libFuzzer 运行库，因此构建会显式拒绝。

## 构建

```bash
cmake --preset clang
cmake --build --preset clang
ctest --preset clang
```

产物位于 `build/clang/`：

- `coverage-budget-supervisor`：预算监控器
- `message_parser` / `state_machine` / `oom_allocator`：模糊目标
- `unit_tests`：单元测试

## 运行一轮预算

```bash
cd config
../build/clang/coverage-budget-supervisor \
  --config state_machine.budget.json --rounds 1
```

再次执行同一命令即可从检查点继续；`--rounds N` 表示连续运行 N 个预算轮次，
每轮独立套用同一份预算，累计写入同一个检查点。

## 工作目录与检查点

每个 campaign 在配置的工作目录下维护：

- `corpus/`：工作语料，新增覆盖样本持续落盘，续跑时自动重放
- `artifacts/`：`crash-*` / `oom-*` / `timeout-*` 复现文件
- `checkpoints/lab_checkpoint.json`：原子写入的可恢复状态
- `checkpoints/round-N-fuzzer.log`：该轮 libFuzzer 完整原始日志

检查点采用临时文件 + `rename` 原子提交，进程在写入中途被杀死也不会留下
截断文件。停止原因、退出码、起止时间、执行数、覆盖/特征边、RSS、产物清单
与跨轮累计值都会保留，详见 `docs/checkpoint-format.md`。

## 配置示例

```json
{
  "fuzzer_binary": "../build/clang/message_parser",
  "corpus_dir": "../work/demo/corpus",
  "artifacts_dir": "../work/demo/artifacts",
  "checkpoint_dir": "../work/demo/checkpoints",
  "seed_corpus_dir": "../seeds/message-parser",
  "budget": {
    "max_total_time_sec": 30,
    "max_executions": 5000000,
    "rss_limit_mb": 512,
    "coverage_stall_sec": 8,
    "input_timeout_sec": 5
  },
  "extra_fuzzer_args": []
}
```

相对路径相对配置文件所在目录解析；`extra_fuzzer_args` 原样透传给 libFuzzer。

## 退出码语义（监控器进程）

- `0`：所有请求轮次正常结束（时间/执行/停滞/内存/信号预算）
- `1`：本轮记录到崩溃或单输入超时，等待人工分诊后可重跑继续
- `2`：命令行参数错误

libFuzzer 子进程退出码到停止原因的映射见
`docs/stop-reasons.md`。
