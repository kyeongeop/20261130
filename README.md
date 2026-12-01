# fuzzlab 证据包导出

面向本地模糊测试实验室的证据包导出工具，用于把一次 libFuzzer 运行的
复核材料打包成安全团队可独立校验的证据包。实现只使用 C++20 标准库、
POSIX 基础接口和仓库内源码，不下载任何第三方依赖。

## 证据包内容

每个包固定覆盖五个证据角色，任一角色缺失都会在包内显式标出：

| 角色 | 包内位置 | 缺失时 |
|---|---|---|
| 运行配置 `run_configuration` | `artifacts/run-config.json` | `missing/run-config.missing.txt` |
| 崩溃日志 `crash_log` | `artifacts/crash.log` | `missing/crash-log.missing.txt` |
| 最小输入 `minimized_input` | `artifacts/minimized-input.bin` | `missing/minimized-input.missing.txt` |
| 统计结果 `statistics` | `artifacts/statistics.txt` | `missing/statistics.missing.txt` |
| 二进制摘要 `binary_digest` | `binary-digest.txt`（SHA-256、大小、来源路径） | `missing/binary.missing.txt` |

包根还包含：

- `manifest.json`：机器可读清单，每个角色带 `present`/`missing` 状态、
  大小、SHA-256 和缺失原因；
- `CHECKLIST.md`：独立校验清单，给出逐条复核命令，缺失项标 `[BLOCKED]`；
- `SHA256SUMS`：包内全部文件的 SHA-256，可用
  `sha256sum --check --strict SHA256SUMS` 验证；
- `README.md`：人工阅读的证据索引和缺失说明。

## 构建

要求 CMake 3.20+、支持 C++20 的编译器。正式模糊测试需要带 libFuzzer、
ASan、UBSan 运行时的 Clang；其他编译器下 `fuzz_target` 退化为单输入
回放程序，仍带 ASan/UBSan 插桩。

```bash
cmake -S . -B build -G Ninja -DCMAKE_CXX_COMPILER=clang++ \
      -DCMAKE_BUILD_TYPE=Debug
cmake --build build
ctest --test-dir build --output-on-failure
```

或使用 preset：`cmake --preset clang-fuzzer && cmake --build
--preset clang-fuzzer && ctest --preset clang-fuzzer`。

## 一键采集与导出

`scripts/run_fuzz_evidence.sh` 依次完成：运行 libFuzzer → 收集
`crash.log` 与统计 → `-minimize_crash=1` 最小化崩溃输入 → 生成
`run-config.json` → 调用 `fuzz-evidence` 导出证据包。

```bash
scripts/run_fuzz_evidence.sh --runs 3000 --label fuzz-lab-20261130 \
    --out evidence-out
```

## 直接调用导出器

```bash
build/fuzz-evidence --label fuzz-lab-20261130 --output evidence-out \
    --binary build/fuzz_target \
    --run-config /path/to/run-config.json \
    --crash-log  /path/to/crash.log \
    --minimized-input /path/to/minimized.bin \
    --statistics /path/to/statistics.txt
```

材料缺失时用 `--missing 角色=原因` 标注，角色名为
`run_configuration`、`crash_log`、`minimized_input`、`statistics`、
`binary_digest`。导出器不会因为证据缺失而失败；包状态会变为
`incomplete` 并写入占位标记，校验清单对应条目标为 `[BLOCKED]`。

## 模糊目标与在审缺陷

`fuzz/fuzz_target.cpp` 实现一个微型帧协议解析器（magic `FZEV` +
tag/长度字节 + 载荷）。在审缺陷是：解码目标固定分配 4 字节，且解析器
信任输入声明的载荷长度而不做边界检查，载荷超过 4 字节即触发
ASan `heap-buffer-overflow`。该缺陷是被复核的发现，请勿在原处“修复”。

## 复核方法

```bash
cd evidence-out
sha256sum --check --strict SHA256SUMS
ASAN_OPTIONS=abort_on_error=1:detect_leaks=0:symbolize=1 \
UBSAN_OPTIONS=halt_on_error=1:print_stacktrace=1 \
  "$(grep -o '\"source_path\": \"[^\"]*fuzz_target[^\"]*\"' manifest.json \
      | head -1 | sed 's/.*: \"//;s/\"$//')" \
  artifacts/minimized-input.bin
```

重放应复现与 `artifacts/crash.log` 相同的 sanitizer 报告和退出码
（134）。报告不一致属于新发现，不能算作本次结论的复现。
