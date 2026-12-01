# 停止原因与 libFuzzer 退出码映射

监控器每轮把 libFuzzer 子进程的退出状态、自身观察到的预算阈值统一归一化为
稳定的 `StopReason` 字符串写入检查点。拼写属于磁盘格式契约，只会新增、不会
改动既有值。

## 监控器主动判定

| StopReason | 触发条件 |
| --- | --- |
| `coverage_stall` | `coverage_stall_sec` 内未发现新的特征边（解析进度行 `ft:`） |
| `signaled` | 收到外部 SIGINT/SIGTERM，或子进程因信号终止且无更高优先级预算 |
| `failed_to_launch` | fuzzer 二进制无法启动（路径错误、非可执行等） |
| `supervisor_error` | 未归类的内部错误 |

## 子进程退出码映射

下列情况下 libFuzzer 自身先触发边界并退出，退出码权威，监控器不会用同轮
观察到的停滞等阈值覆盖它。

| libFuzzer 退出码 | 含义 | StopReason |
| --- | --- | --- |
| 0 | `-max_total_time` 或 `-runs` 达到，正常结束 | `time_budget` / `execution_budget` |
| 1 | ASan/UBSan 等 sanitizer 发现 | `crash` |
| 71 | 超过 `-rss_limit_mb`，OOM | `memory_budget` |
| 75 | 单输入超过 `-timeout` | `input_timeout` |
| 76 | LSan 泄漏 | `crash` |
| 77 / 72 | libFuzzer 收到信号后的优雅退出（不同 LLVM 版本取值不同，本工具链 clang 21 为 72） | `signaled` |
| 127 | 无法 exec | `failed_to_launch` |

退出码为 0 时，监控器通过解析到的累计执行数与 `max_executions` 比较来区分
`execution_budget` 与 `time_budget`。

## 优雅停止协议

监控器侧阈值（覆盖停滞、外部信号、时间兜底）触发时：

1. 向子进程发送 `SIGTERM`，libFuzzer 打印 `run interrupted; exiting` 并
   完成当前输入、刷新语料与最终统计；
2. 在宽限期（默认 3 秒）内非阻塞 `waitpid` 回收；
3. 宽限期结束仍存活则升级 `SIGKILL`，随后再回收，保证不留僵尸进程；
4. 排空 stderr 管道，落盘该轮 fuzzer 日志，再原子提交检查点。

因此无论从哪条路径停止，已生成的语料样本和复现文件都不会丢失。
