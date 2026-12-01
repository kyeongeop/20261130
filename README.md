# CrashLab

本地模糊测试实验室的崩溃簇整理页。它把 libFuzzer 产出的几十条相似 ASan / UBSan
报告归并成少量可处理簇，并保留人工拆分能力。

技术栈全部在仓库内实现：C++20、CMake、POSIX socket、原生 HTML/CSS/JavaScript，
不依赖第三方网络、JSON 或前端框架。模糊测试目标使用 libFuzzer，应用与测试可用
ASan + UBSan 构建。

## 功能

- 从错误类型、规范化后的前 6 个栈帧、输入摘要生成 64 位 FNV-1a 签名。
- 自动归并相同签名的报告，汇总重复次数、受影响构建、报告数和首末出现时间。
- 每簇展示代表输入、栈帧、构建分布，并可展开查看全部原始报告。
- 人工拆分：选择误合并的报告移入独立手动簇；可一键恢复自动聚类。
- JSON 持久化、搜索、错误类型/构建筛选、排序和报告导入。
- 解析 `rawReport` 中的 ASan / UBSan 文本，自动提取错误类型和栈帧。

## 构建与运行

```bash
cmake -S . -B build -G Ninja
cmake --build build -j
ctest --test-dir build --output-on-failure
./build/crashlab-server
```

打开 <http://127.0.0.1:8080>。首次启动会写入 30 条演示报告，便于直接查看聚类效果。
状态默认保存在 `crashlab-data/state.json`。

```bash
./build/crashlab-server \
  --host 127.0.0.1 \
  --port 8080 \
  --data crashlab-data/state.json \
  --web-root web
```

`--port 0` 会选择一个空闲端口并在启动日志中打印实际端口。

## ASan / UBSan

使用任意支持这两种 sanitizer 的编译器：

```bash
cmake -S . -B build-asan -G Ninja \
  -DCRASHLAB_ENABLE_SANITIZERS=ON \
  -DCRASHLAB_ENABLE_FUZZING=OFF
cmake --build build-asan -j
ASAN_OPTIONS=detect_leaks=1 ctest --test-dir build-asan --output-on-failure
```

## libFuzzer

libFuzzer 需要带运行时支持的 Clang。仓库提供 `sanitized` CMake preset：

```bash
cmake --preset sanitized
cmake --build --preset sanitized
ctest --preset sanitized

mkdir -p artifacts
./build-sanitized/crashlab-fuzzer \
  -max_total_time=60 \
  -artifact_prefix=artifacts/
```

若当前编译器不支持 `-fsanitize=fuzzer`，CMake 会输出明确提示并跳过该目标；应用与
单元测试不受影响。`fuzz/crash_target.cpp` 故意包含内存越界与有符号溢出路径，用于
生成本地 ASan / UBSan 样本，绝不会链接进 `crashlab-server`。

## 签名规则

签名输入固定为三个维度：

```text
crashlab-v1
<规范化错误类型>
<前 6 个规范化栈帧，使用 | 连接>
<小写、折叠空白后的输入摘要>
```

帧规范化会去掉 `#序号`、地址、偏移和函数参数，只保留函数名、文件 basename 与行号，
例如 `http::parse_header@parser.cpp:84`。因此不同构建、不同 ASLR 地址的同一崩溃会
归入同一簇。

## 导入报告

`POST /api/reports` 接受单个对象、报告数组，或包含 `reports` 数组的对象。

```json
{
  "id": "raw-asan-001",
  "build": "asan-linux-1900",
  "occurrences": 7,
  "inputSummary": "POST /api/items X-Trace header body json",
  "input": "POST /api/items HTTP/1.1\nX-Trace: aaa\n\n{}",
  "rawReport": "==12==ERROR: AddressSanitizer: heap-buffer-overflow\n    #0 0x55d3 in http::parse_header(...) /src/http/parser.cpp:84:17\nSUMMARY: AddressSanitizer: heap-buffer-overflow /src/http/parser.cpp:84"
}
```

可省略 `rawReport`，直接提供 `errorType` 与 `stackFrames`。`inputSummary` 省略时由
`input` 自动生成。报告 `id` 省略时由服务分配。

## HTTP API

| 方法 | 路径 | 用途 |
| --- | --- | --- |
| `GET` | `/api/health` | 健康检查与报告数 |
| `GET` | `/api/clusters` | 统计、筛选元数据和完整簇视图 |
| `GET` | `/api/clusters/:id` | 单个簇 |
| `POST` | `/api/reports` | 导入并重新聚类 |
| `POST` | `/api/clusters/:id/split` | `{ "reportIds": [...], "label": "..." }` |
| `POST` | `/api/clusters/:id/restore` | 恢复手动簇到自动签名聚类 |

手动簇 ID 形如 `manual-a1b2c3d4e5f6`；手动状态按报告持久化，服务重启后仍保留。

## 目录

```text
include/crashlab/   数据模型、JSON、签名和存储接口
src/                聚类核心、POSIX HTTP 服务、演示数据
web/                崩溃簇整理页面
fuzz/               libFuzzer 目标
tests/              无第三方依赖的单元测试
```

测试覆盖栈帧归一化、签名的三个输入维度、构建/重复汇总、手动拆分与恢复、状态重载
以及 JSON 往返。
