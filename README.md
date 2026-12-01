# fuzzlab 语料实验室

一个只依赖 C++20 标准库与系统基础库的本地模糊测试语料管理器。它把
libFuzzer 目录式语料导入内容寻址存储，按 SHA-256 摘要去重，并持久化每个
样本的来源路径、首次出现时间与标签。

## 核心语义

- **身份稳定**：样本 ID 是内容 SHA-256（64 位小写十六进制）。文件重命名、
  移动或再次从另一目录导入，只要字节相同就是同一个样本。
- **去重**：导入时一边复制一边计算摘要。新内容创建样本；已有摘要只增加
  一次路径观测，不改变 ID、首次出现时间或标签。
- **来源可追溯**：`source` 是第一次观测到的路径；`paths` 保留所有历史
  观测路径及各自的首次/最近出现时间。
- **标签持久化**：标签按样本保存，可增加、删除、整体替换和按标签过滤。
- **对象完整**：语料字节复制到 `objects/<摘要前两位>/<其余摘要>`，因此
  原始文件被移动、删除后仍可导出和校验。

默认存储目录是 `./.fuzz-corpus`，可通过 `--store PATH` 或环境变量
`FUZZLAB_STORE` 指定。

## 构建

```bash
cmake -S . -B build -G Ninja -DCMAKE_BUILD_TYPE=Debug
cmake --build build
ctest --test-dir build --output-on-failure
```

默认启用 ASan 与 UBSan。可用 `-DFUZZLAB_ENABLE_SANITIZERS=OFF` 关闭。
如果使用带 libFuzzer 运行时的 Clang，会生成真正的 libFuzzer 目标；使用
GCC 或其他编译器时，`fuzzlab_fuzzer` 是可从标准输入或文件读取输入的
确定性兼容 harness。

Clang 示例：

```bash
cmake -S . -B build-clang -G Ninja \
  -DCMAKE_CXX_COMPILER=clang++ \
  -DFUZZLAB_ENABLE_SANITIZERS=ON
cmake --build build-clang
./build-clang/fuzzlab_fuzzer -max_total_time=60
```

## 使用

```bash
# 初始化并导入一个语料目录，可同时打标签
./build/fuzzlab --store lab init
./build/fuzzlab --store lab import --tag seed --tag parser corpus/

# 查看样本；每行含完整 ID、大小、首次出现时间、标签和首次来源
./build/fuzzlab --store lab list
./build/fuzzlab --store lab list --tag seed
./build/fuzzlab --store lab list --tag seed --tag crash --json

# 用完整 ID 或唯一前缀查看来源路径历史
./build/fuzzlab --store lab show 7f7db9a0

# 标签管理
./build/fuzzlab --store lab tag add 7f7db9a0 regression crash
./build/fuzzlab --store lab tag remove 7f7db9a0 crash
./build/fuzzlab --store lab tag set 7f7db9a0 seed parser
./build/fuzzlab --store lab tag list

# 导出单个样本，或生成 libFuzzer 可直接使用的平铺语料目录
./build/fuzzlab --store lab export 7f7db9a0 ./one-input
./build/fuzzlab --store lab materialize ./flat-corpus --tag seed
./build-clang/fuzzlab_fuzzer ./flat-corpus

# 重新计算所有对象摘要并检查缺失/损坏
./build/fuzzlab --store lab verify
./build/fuzzlab --store lab stats
```

在脚本中建议使用 `list --json` 记录批次快照：

```bash
./build/fuzzlab --store lab import corpus-batch-42/
./build/fuzzlab --store lab list --json > runs/batch-42.json
```

JSON 中包含 `id`、`size`、`first_seen`、`last_seen`、`source`、`tags` 和
完整的 `paths` 观测历史。时间均为 UTC ISO 8601（纳秒精度）。

## 存储布局

```text
lab/
  manifest.tsv
  objects/
    7f/
      7db9a0d96bebdf0a332736ec09c6dbe89b40b72683df6aaad8100d3cf43532
```

`manifest.tsv` 是带版本头的可读 TSV。路径和标签经过百分号转义，写入时
先写临时文件再原子替换，避免中断留下半份索引。所有写操作按单进程使用设计；
多个进程同时写同一个 store 不受支持。

## 代码结构

- `include/fuzzlab/sha256.hpp`、`src/sha256.cpp`：无外部依赖的流式 SHA-256。
- `include/fuzzlab/corpus_store.hpp`、`src/corpus_store.cpp`：导入、去重、
  来源、标签、校验与持久化。
- `src/main.cpp`：`fuzzlab` 命令行与 JSON 输出。
- `tests/`：摘要向量、身份稳定性、持久化、标签和 CLI 回归测试。
- `fuzz/corpus_fuzzer.cpp`：libFuzzer 入口，交叉检查流式与一次性摘要结果。
