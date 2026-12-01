# fuzzlab

一个只使用 C++20、CMake、POSIX 系统接口和仓库源码的本地模糊测试实验室。
服务为任务保存进程租约、心跳和逐输入消费账本；服务被 `SIGKILL` 后，重启时
会区分仍在运行、已失联和已完成的任务，并把失联任务重新排队，同时从账本
继续未开始的输入。

## 构建

完整构建需要带 libFuzzer/Compiler-RT 的 Clang：

```bash
cmake -S . -B build -G Ninja \
  -DCMAKE_BUILD_TYPE=RelWithDebInfo \
  -DCMAKE_CXX_COMPILER=clang++
cmake --build build
ctest --test-dir build --output-on-failure
```

`fuzzlab_core`、`fuzzlab` 和测试默认启用 `-fsanitize=address,undefined`。
`fuzz_target` 额外启用 `-fsanitize=fuzzer`。使用 GCC 时服务仍可构建和测试，
但 CMake 会警告 libFuzzer 目标需要 Clang。

## 快速使用

```bash
build/fuzzlab --root ./lab init
build/fuzzlab --root ./lab submit --name seed-batch --runs 5000 fuzz/corpus
build/fuzzlab --root ./lab serve --once
build/fuzzlab --root ./lab status --json
```

默认根目录可用 `FUZZLAB_HOME` 设置。`submit` 接受文件和目录；目录会递归
收集普通文件并排序。`serve` 的默认 fuzzer 是同一构建目录中的
`fuzz_target`，也可以用 `--fuzzer PATH` 指定任何兼容 libFuzzer 参数的可执行
文件。

持续运行服务：

```bash
build/fuzzlab --root ./lab serve \
  --lease-ms 4000 --heartbeat-ms 1000
```

`--once` 最多处理一个排队任务，适合脚本和测试。没有 `--once` 时服务轮询队列，
直到收到 `SIGINT`/`SIGTERM`。

## 异常退出恢复

服务启动后先获取根目录的独占服务锁，再执行恢复扫描：

- `queued`：保持排队。
- `running`：读取任务状态和 `heartbeat` 文件。只有租约未过期、心跳有效，
  且记录的 PID、boot ID、进程启动 tick 都匹配时，才归类为仍在运行并保留。
- `lost`：租约为空、心跳过期或所属进程已死。任务转为 `queued`，保留原任务
  ID、输入清单和消费账本，等待重新执行。
- `completed`/`failed`：终态，不因恢复而改变。

每次启动都会输出类似：

```text
recovery running=0 lost=1 completed=2 queued=0 failed=0 requeued=1
requeued task-...
```

也可以单独执行恢复扫描（服务必须未占用该根目录）：

```bash
build/fuzzlab --root ./lab recover --json
```

### 租约与心跳

服务实例的进程身份由 PID、内核 boot ID、`/proc/<pid>/stat` 启动 tick 和随机
实例 ID 组成。租约文件为 `service/lease`，默认每 1 秒刷新一次，租期 4 秒。
当前任务另有 `tasks/<id>/heartbeat`，恢复时与任务状态中的租约字段共同判断。

PID 被复用时，boot ID 或启动 tick 不匹配，旧任务仍会判为失联。子 fuzzer
进程通过 Linux `PR_SET_PDEATHSIG` 跟随服务退出，避免服务死亡后留下继续消费
输入的孤儿进程。

### 不重复消费同一批输入

提交阶段：

1. 计算输入数量和每个输入内容的 SHA-256，得到批次键。
2. 在根目录状态锁内扫描已有任务；相同批次直接返回原任务 ID。
3. 新任务先把输入复制到不可变目录、写完整清单并 `fsync`，最后原子重命名
   发布任务目录。

执行阶段：

1. 清单中的每个索引只允许写入一条消费意图 `S`；写入并 `fsync` 后才启动
   fuzzer。
2. fuzzer 结束后追加结果 `D`。`S` 已存在但 `D` 缺失，表示进程在消费窗口内
   异常退出。
3. 失联任务重新执行时跳过所有已有 `S` 的索引，只运行未开始的输入。

因此同一任务恢复后不会对同一个索引再次调用 fuzzer。如果崩溃发生在写入 `S`
之后、fuzzer 真正启动之前，该输入会被保守地视为已消费，这是用“最多一次”
换取不重复消费；剩余输入仍会继续。相同批次无论重新提交多少次，都复用同一
任务和同一账本。

## 任务目录

```text
lab/
  service.lock
  service/lease
  state.lock
  tasks/<task-id>/
    state
    manifest.tsv
    progress.log
    heartbeat
    inputs/
    corpus/<index>/
    logs/input-<index>.log
    artifacts/
```

`state`、清单和心跳使用同目录临时文件加 `fsync`/`rename` 原子替换；
`progress.log` 使用追加写和 `fsync`。

## 测试与故障注入

`recovery_test` 验证 SHA-256、批次去重、租约分类、失联重排和终态保持。
`integration_test` 覆盖两种真实退出路径：第一个输入已落盘后由故障注入终止，
以及 fuzzer 子进程仍在消费时直接 `SIGKILL` 服务。恢复后检查：

- 启动恢复报告 `lost=1 requeued=1`；
- 三个原始输入最终各被消费一次，没有重复；
- 已完成场景恰有三条 `S` 和三条 `D`，消费中崩溃场景有三条 `S`、两条 `D`，
  恢复时跳过在途输入；
- 任务达到 `completed`；
- 完成后重新提交相同批次仍返回原任务 ID。

手动复现可以使用仅用于故障注入的参数 `--crash-after-consume N`，它会在第 N
个输入结果落盘后立即 `SIGKILL` 服务：

```bash
build/fuzzlab --root ./lab serve --once --crash-after-consume 1
build/fuzzlab --root ./lab serve --once
build/fuzzlab --root ./lab status --json
```

直接运行 sanitizer + libFuzzer 目标：

```bash
./build/fuzz_target -runs=10000 fuzz/corpus
```

## 代码结构

- `src/store.cpp`：批次提交、内容去重、不可变清单和原子状态文件。
- `src/recovery.cpp`：进程身份、服务租约、任务租约判定和启动恢复。
- `src/runner.cpp`：任务认领、心跳、消费账本、子进程监督和续跑。
- `src/main.cpp`：`init`、`submit`、`serve`、`recover`、`status` 命令。
- `fuzz/fuzz_target.cpp`：带长度检查的 libFuzzer 示例目标。

当前实现面向单机单一服务实例；租约依赖本地系统时钟和 Linux 的 `/proc`、
`flock`、`fsync`、原子 `rename` 语义。
