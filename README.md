# FuzzLab 结果版本对比

一个只依赖 C++20 标准库和仓库源码的本地模糊测试实验室工具，用于比较编译器升级前后两轮
libFuzzer 结果的崩溃签名、覆盖率和语料差异。

## 功能

- 将两轮快照归类为 `added`、`fixed`、`persistent`、`disappeared` 四类。
- 崩溃按规范化签名匹配：当前轮独有为新增，基线独有为修复，两轮都有为持续。
- 覆盖率按稳定位置 ID 匹配，并支持 `edges`、`lines` 等覆盖率指标的前后差值和百分比变化。
- 语料按 `sha256`、`hash`、`id` 或 `path` 匹配：新增、持续、消失。
- 未知或未符号化签名进入独立的 `unknown_signatures` 区域，不参与主签名分类。
- 所有输出按稳定 ID 的字典序生成；`run.timestamp`、`duration_ms` 和输入顺序不影响排序。
- 提供文本与 JSON 两种报告，以及适合 CI 的 `--fail-on-new-crashes` 退出码。
- CMake 默认启用 ASan 和 UBSan。Clang 下构建 libFuzzer 目标，其他编译器下构建可回放
  同一 harness 的消毒器版本。

## 构建与测试

要求 CMake 3.20+、支持 C++20 的编译器。实际使用 libFuzzer 时需要 Clang 自带运行时；
仓库不下载任何第三方依赖。

```bash
cmake -S . -B build -G Ninja -DCMAKE_BUILD_TYPE=Debug
cmake --build build
ctest --test-dir build --output-on-failure
```

仓库内示例：

```bash
./build/fuzzlab-compare \
  --baseline examples/results/v1.json \
  --current examples/results/v2.json

./build/fuzzlab-compare \
  -b examples/results/v1.json \
  -c examples/results/v2.json \
  --format json --output comparison.json
```

新增崩溃时，下面命令返回退出码 `3`：

```bash
./build/fuzzlab-compare -b examples/results/v1.json \
  -c examples/results/v2.json --fail-on-new-crashes
```

退出码：`0` 成功，`1` 参数/文件/JSON/快照错误，`3` 检出新增崩溃。

## 结果快照格式

输入是每轮 fuzzing 完成后生成的 JSON 快照。最小示例：

```json
{
  "label": "compiler-gcc-15",
  "run": {"timestamp": "2026-11-30T12:00:00Z", "duration_ms": 900000},
  "crashes": [
    {"signature": "AddressSanitizer: heap-buffer-overflow in parse", "count": 2,
     "sample": "crash-1234"},
    {"id": "stack-42", "signature": "unknown: 0x10 -> 0x20",
     "known": false, "count": 1}
  ],
  "coverage": {
    "points": ["src/parser.cpp:41", "src/parser.cpp:52"],
    "metrics": {
      "edges": {"covered": 146, "total": 205},
      "lines": {"covered": 81, "total": 123}
    }
  },
  "corpus": [
    {"sha256": "3f786850e387550f", "path": "corpus/seed", "size": 32}
  ]
}
```

约定如下：

- `crashes` 可以是数组，也可以是 `{"签名": 次数}` 映射；数组元素支持 `signature`、
  `count`/`occurrences`/`hits`、`sample`、`known`/`symbolized`、`id`。
- 签名会去除首尾空白并折叠连续空白用于匹配；展示值保持规范化后的原始文本。
- 未提供 `signature`、显式 `known: false`，或签名以 `unknown:`/
  `unsymbolized:` 开头时，视为未知签名。
- `coverage.points` 是稳定位置 ID 集合；`metrics` 中每项必须包含
  `covered` 和 `total`。也接受根对象上的 `covered`/`total`。
- `corpus` 可以是数组或按 ID 映射的对象。ID 优先级为
  `sha256`、`hash`、`sha1`、`content_hash`、`id`、`path`。
- 时间戳、运行耗时和其他展示元数据不参与匹配或排序。

## 分类规则

| 对象 | 仅当前轮 | 两轮都有 | 仅基线轮 |
| --- | --- | --- | --- |
| 崩溃签名 | `added` | `persistent` | `fixed` |
| 覆盖率点 | `added` | `persistent` | `disappeared` |
| 语料条目 | `added` | `persistent` | `disappeared` |

崩溃的“消失”在语义上表示缺陷修复，因此归入 `fixed`。覆盖率与语料的“消失”表示基线中
存在但当前轮缺失。覆盖率指标不强行套用四类，而是展示 covered/total 和百分点差值。

未知签名列表始终单独输出。即使两轮中存在相同未知 key，也只显示基线/当前次数，不会进入
`changes.added`、`changes.fixed` 或摘要计数。

## 确定性排序

报告顺序只来自稳定业务键：

- 崩溃签名使用规范化后的签名字典序。
- 覆盖率点使用位置 ID 字典序。
- 语料使用内容哈希/ID 字典序。
- 覆盖率指标使用指标名字典序。
- 未知签名使用未知 key 字典序。

比较器不读取操作系统时间，不使用发现时间、文件修改时间或运行耗时排序。单元测试会用不同的
`run.timestamp`、`duration_ms` 和逆序输入构造快照，断言生成报告逐字节一致。

## libFuzzer 与消毒器

Clang 构建会生成 `fuzzlab-fuzz`：

```bash
cmake -S . -B build -G Ninja -DCMAKE_CXX_COMPILER=clang++ \
  -DCMAKE_BUILD_TYPE=Debug
cmake --build build
./build/fuzzlab-fuzz fuzz/corpus -max_total_time=60
```

harness 用 `\n---\n` 分隔两轮快照，并覆盖 JSON 解析、快照解析、对比和报告生成。若没有
Clang，CMake 会生成 `fuzzlab-replay`；默认配置下它运行同一 harness 并链接 ASan/UBSan：

```bash
./build/fuzzlab-replay fuzz/corpus/two-rounds.txt
```

关闭消毒器可显式传入 `-DFUZZLAB_ENABLE_SANITIZERS=OFF`；关闭模糊目标可传入
`-DFUZZLAB_BUILD_FUZZER=OFF`。生产对比器建议保持默认开启。
