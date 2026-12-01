# fuzzlab

`fuzzlab` 是一个只依赖 C++20 标准库、POSIX 基础接口和仓库内源码的本地
模糊测试实验室。它把“同一次运行”的二进制摘要、命令行、环境变量、随机
种子和输入集合保存为可审计的运行快照，并在重放前逐项检查当前条件。

条件不一致时，工具先输出 `[DIFFERENT]` 差异，再继续使用快照中的副本执行，
因此不会被一个与崩溃无关的环境差异直接挡在门外。重放成功后，`record` 时
记录的进程退出码或信号也必须一致。

## 构建

要求：

- CMake 3.20 或更新版本
- 支持 C++20 的 Clang，并带有 libFuzzer、ASan、UBSan 运行时
- Linux/POSIX 系统调用接口

```bash
cmake -S . -B build -G Ninja \
  -DCMAKE_BUILD_TYPE=Debug \
  -DCMAKE_CXX_COMPILER=clang++
cmake --build build -j
ctest --test-dir build --output-on-failure
```

使用 CMake preset：

```bash
cmake --preset clang-fuzzer
cmake --build --preset clang-fuzzer
ctest --preset clang-fuzzer
```

如果配置时编译器不是 Clang，核心库和 CLI 仍可构建，但会明确警告并跳过
`fuzz_target`。仓库不会链接外部 JSON、摘要或进程管理库。

## 快速开始

先运行模糊目标：

```bash
mkdir -p runs/corpus
cp fuzz/corpus/* runs/corpus/
./build/fuzz_target -seed=7 -runs=100000 -max_len=64 runs/corpus
```

libFuzzer 崩溃后通常会留下一个 `crash-*` 文件。把崩溃运行记录为快照：

```bash
./build/fuzzlab record \
  --snapshot runs/crash-001 \
  --seed 7 \
  --input crash-abc123 \
  -- ./build/fuzz_target -runs=1 -seed=7 crash-abc123
```

记录期间目标仍会真实执行，因此 `record` 会传播目标退出码或
`128 + signal`；快照会在执行前写好，并在执行后补写结果。查看和重放：

```bash
./build/fuzzlab inspect runs/crash-001
./build/fuzzlab replay runs/crash-001
```

也可以把整个语料目录作为输入集合。目录中的普通文件会递归复制到快照，
命令中指向该目录或目录内文件的路径会在重放时改写到快照副本：

```bash
./build/fuzzlab record \
  --snapshot runs/corpus-run \
  --seed 7 \
  --input fuzz/corpus \
  -- ./build/fuzz_target -runs=1000 -seed=7 fuzz/corpus
```

`record` 的目标命令必须放在 `--` 后面。若同时给出 `--seed N` 和
`-seed=N`，两者必须一致。

## 重放与差异

默认重放会对比：

- 当前工作目录
- 目标二进制路径及 SHA-256
- 命令行参数
- 通过 `FUZZLAB_SEED` 和 `-seed=` 表达的随机种子
- 当前进程环境变量
- 原始输入集合是否存在、增删或内容变化
- 快照内输入副本的完整性和是否符合清单

差异示例：

```text
Condition differences: 2
[DIFFERENT] seed
  recorded: 7
  current:  8
[DIFFERENT] environment.FOO
  recorded: <absent>
  current:  bar
[NOTE] replay uses the stored input copies under the snapshot, not the original input paths
Conditions differ; replay continues with the selected snapshot values.
Replay result: exit 0
```

退出码：

- `0`：条件一致，且退出码或信号与记录一致
- `1`：用法或快照读取错误
- `2`：条件存在差异；默认仍会继续重放并打印结果
- `3`：条件一致，但本次退出码或信号与记录不一致

可用选项：

```bash
# 只检查，不执行
./build/fuzzlab replay runs/crash-001 --check-only

# 在另一台机器上指定等价构建产物
./build/fuzzlab replay runs/crash-001 --binary /path/to/fuzz_target

# 用不同 seed 对比，并继续执行
./build/fuzzlab replay runs/crash-001 --seed 8

# 环境变量覆盖只用于比对和执行，不修改调用者环境
./build/fuzzlab replay runs/crash-001 --env ASAN_OPTIONS=abort_on_error=1

# 环境噪声过大时跳过环境变量比对
./build/fuzzlab replay runs/crash-001 --no-env-check

# 提供候选命令行，与记录值比较后按候选命令行执行
./build/fuzzlab replay runs/crash-001 -- \
  /path/to/fuzz_target -runs=1 -seed=7 crash-abc123
```

实际执行使用快照中的环境变量（叠加显式 `--env`）、工作目录、seed 和
输入副本；`--seed` 会同步更新 `FUZZLAB_SEED` 以及命令中的
`-seed=`/`--seed=`。环境比对针对调用 `fuzzlab` 的当前进程，因此看到
`[DIFFERENT] environment.*` 不会阻止执行。

## 快照内容

一个快照目录包含：

```text
runs/crash-001/
├── snapshot.manifest
└── inputs/
    ├── 0000-crash-abc123
    └── 0001-corpus/
        └── ...
```

`snapshot.manifest` 是纯文本、逐行 `key=value` 格式。值中的控制字符和
`%` 使用 `%HH` 转义。主要字段：

- `seed`、`cwd`、`binary.path`、`binary.sha256`
- `argv.count` 与 `argv.N`：完整且保序的命令行
- `env.count`、`env.N.name`、`env.N.value`：完整环境变量
- `root.count`、`root.N.*`：输入根路径、类型和快照内位置
- `input.count`、`input.N.*`：每个文件的原始路径、相对路径、副本路径、
  SHA-256 和字节数
- `result.kind`、`result.code`：`exit`、`signal`、`spawn-error` 或 `unset`

写入清单使用同目录临时文件加原子重命名。读取时会校验格式版本、摘要长度、
输入根索引，以及所有副本路径必须位于快照的 `inputs/` 下，拒绝
`../`/绝对路径逃逸。

## 测试

```bash
ctest --test-dir build --output-on-failure
```

测试覆盖：

- SHA-256 标准向量
- 清单转义与往返
- 二进制、seed、环境变量和输入变更的差异检测
- 匹配重放、差异后继续重放、`--check-only`
- 目录输入子文件重映射到快照副本
- 真实 ASan 崩溃的记录与信号/退出码一致重放
- libFuzzer 冒烟运行

`fuzz_target` 中的 `BOOM` 和 `OVER` 哨兵分别用于验证 ASan 越界和 UBSan
有符号整数溢出接管；正常模糊测试语料不依赖它们。

## 边界

- 快照记录二进制摘要但不内嵌二进制；跨机器重放时请用 `--binary` 指向
  同一源码、同一编译器与 sanitizer 配置构建出的二进制。
- 输入目录目前拒绝符号链接，只复制普通文件；空目录不会作为文件集合元素。
- 快照能够执行命令并注入环境变量，只应重放可信来源的快照。
