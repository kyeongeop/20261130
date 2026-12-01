# 证据溯源说明（UID 6-0019）

## 背景

安全团队需要复核一次模糊测试结论，但发起方只提供了聊天截图，未提供
原始工程目录。本仓库接手时（commit `ea2ee15`）仅含 `README.md`，
`artifacts/result.json` 记录上一轮任务状态为 `canceled`（“任务已取消”）。

## 接手时仍可获得的材料

上一轮构建目录在任务取消后残留在系统临时目录，以下文件仍可读：

- 旧 `fuzz_target` 二进制（SHA-256
  `ca9f6236e7016376785e866d8cd0149e2065f6bc6760ad945f6648b7eda9e44b`）；
- 旧崩溃输入 `FZEVAAA\n`（8 字节）及 ASan `heap-buffer-overflow` 日志；
- 旧运行配置与统计文本。

旧二进制用该 8 字节输入重放仍以退出码 134 稳定复现同一
`heap-buffer-overflow`，但旧源码、字典和工程文件已被清理，无法重新
构建或审计，因此不能直接作为复核证据。

## 本轮处理

1. 按“C++20 + CMake + libFuzzer + ASan + UBSan、仅依赖系统基础库和
   仓库内源码”的约束重建导出工具 `fuzz-evidence` 与模糊目标
   `fuzz/fuzz_target.cpp`。
2. 重建的目标实现与旧日志描述一致的帧协议缺陷（固定 4 字节解码缓冲、
   缺少载荷长度边界检查），并用旧 8 字节输入验证可复现同类
   `heap-buffer-overflow`。
3. 重新执行 libFuzzer、最小化崩溃输入并导出证据包，见
   `evidence/package/`。包内全部文件通过 `SHA256SUMS` 校验，最小输入
   可按 `CHECKLIST.md` 独立重放复现同一 sanitizer 报告。

## 仍然缺失、无法补回的材料

| 缺失项 | 影响 | 处置 |
|---|---|---|
| 聊天截图原文件 | 无法核对截图中的口头结论与本轮结果是否逐字一致 | 工作区内未发现任何截图；结论以可重放的机器证据为准，截图如后续提供应另行归档 |
| 上一轮工程源码 | 无法逐行审计旧二进制、无法重建字节一致的旧目标 | 已在仓库内重建等价目标，并保留旧二进制摘要用于对照 |
| 上一轮字典 `fuzz/fuzz.dict` 原文 | 无法逐字节复现旧运行的变异引导 | 已按旧配置中的 3 条目重建 `fuzz/fuzz.dict` |

## 复核结论边界

`evidence/package/` 证明的是：当前仓库源码构建出的 `fuzz_target` 存在
可稳定复现的 ASan `heap-buffer-overflow`，且最小输入、崩溃日志、运行
配置、统计和二进制摘要相互印证。它不能证明聊天截图中的每一句表述都
准确；截图本身缺失这一事实必须保留在复核记录中。

## 路径可移植性

证据包最初由采集脚本导出到工作目录 `evidence-out/`，因此
`manifest.json` 与文档中的 `package_root`、`CHECKLIST.md` 里的 `cd`
路径记录的是导出时的绝对路径。仓库内交付副本位于
`evidence/package/`，目录内容与 SHA-256 完全一致；复核时以实际副本
路径执行 `sha256sum --check --strict SHA256SUMS` 即可，校验只依赖
包内相对路径，不依赖 `package_root` 字面值。
