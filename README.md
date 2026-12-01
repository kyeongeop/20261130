# fuzzlab — 本地模糊测试任务队列

面向本地模糊测试实验室的有优先级任务队列。多个项目可以同时提交任务，
守护进程按优先级与资源上限统一调度，支持暂停、恢复和取消。

## 特性

- **优先级调度**：数值越大优先级越高；同优先级按提交顺序 FIFO。
  正在运行的任务不会被新提交的高优先级任务抢占，避免破坏正在写入的
  libFuzzer 语料与崩溃产物。
- **暂停 / 恢复**：对运行中的任务进程组发送 `SIGSTOP` / `SIGCONT`；
  排队中的任务暂停后不会被调度。暂停会释放并发槽位，恢复时若槽位不足
  则重新排队。
- **取消**：先 `SIGTERM` 宽限 5 秒，再 `SIGKILL`；取消后删除任务的
  `scratch/` 临时目录，但保留 `fuzzer.log` 以及已落盘的产物。
- **资源上限**：全局并发数与内存上限；每个任务可单独指定内存上限。
  优先使用 cgroup v2 的 `memory.max`，无权限时自动回退到 `RLIMIT_AS` /
  `RLIMIT_DATA`，并支持每任务 CPU 时间上限 `RLIMIT_CPU`。
- **崩溃恢复**：任务状态、序号与资源配置落盘（原子 rename）。守护进程
  重启后，上次仍在运行/暂停的任务标记为 `FAILED`（原因
  `interrupted by daemon restart`），排队任务自动恢复调度。
- **零外部依赖**：仅使用 C++20 标准库与 Linux 系统调用，IPC 采用
  Unix domain socket 上的 base64 编码 key=value 文本协议。

## 构建

```bash
cmake -S . -B build
cmake --build build -j
ctest --test-dir build --output-on-failure
```

可选的 libFuzzer 示例目标（`fuzz/`，带 ASan + UBSan）仅在检测到
`clang++` 时自动构建；本机无 clang 时可用仓库自带的 `mock_fuzzer`
完成全部端到端测试。

## 使用

```bash
# 启动守护进程（默认双 fork 后台化；-f 前台运行）
fuzzlabd
fuzzlabd --foreground --work-dir /var/tmp/fuzzlab

# 提交任务（priority 越大越优先，mem 支持 K/M/G 后缀）
fuzzlab submit --binary /opt/fuzz/json_token_fuzzer \
  --name parser-proj-a --priority 10 --mem 1G \
  --args "-max_total_time=300 -artifact_prefix=artifacts/"

fuzzlab list
fuzzlab info task-000003
fuzzlab pause  task-000003
fuzzlab resume task-000003
fuzzlab cancel task-000003 --reason "priority fix merged"

# 资源上限：最多 4 个并发，全局内存 8 GiB，单任务 CPU 3600 秒
fuzzlab limits --max-concurrent 4 --memory-limit 8G --cpu-seconds 3600

fuzzlab remove task-000003   # 仅清理已结束任务的记录
```

环境变量：

- `FUZZLAB_HOME`：数据目录，默认 `~/.local/share/fuzzlab`
- `FUZZLAB_SOCKET`：覆盖 Unix socket 路径

## 目录布局

```
$FUZZLAB_HOME/
  daemon.sock              # IPC socket（0600）
  daemon.log               # 守护进程日志
  state/tasks.db           # 任务状态（原子写入）
  state/config             # 资源上限
  state/seq                # 任务序号
  tasks/<task-id>/
    fuzzer.log             # 子进程 stdout/stderr，取消后保留
    scratch/               # 子进程工作目录，取消时删除
    artifacts/             # 崩溃产物等
    corpus/                # 本地语料目录
```

## 设计要点

- 每个 fuzzer 在独立进程组中运行，信号按进程组投递，暂停/取消不会误伤
  守护进程本身。
- 调度循环每 200ms 轮询一次：先 `waitpid(WNOHANG)` 回收子进程，再按
  并发与内存门槛从优先级队列拉起任务，最后处理 IPC 请求。
- 取消排队任务时直接出队并清理 `scratch/`；取消运行中任务时先把状态置
  为 `CANCELLED` 再回收，保证退出处理路径不会误判为 `FAILED`。
- 提交时把二进制路径规范化为绝对路径，因为子进程会 `chdir` 到自己的
  `scratch/` 目录。

## 测试

- `test_units`：base64、协议编解码、优先级排序、任务序列化与持久化。
- `integration`：用 `mock_fuzzer` 覆盖并发上限、优先级不抢占、
  暂停释放槽位、取消清理与日志保留、内存上限触发失败、重启状态恢复。
