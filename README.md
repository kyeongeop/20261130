# 固件清点与发布系统（fwctl）

`fwctl` 负责固件镜像的入库清点、容器格式识别与发布前证据留存。部分厂商
固件使用自定义容器，自动识别无法覆盖全部形态；本系统对未知格式执行**降级
处理**而不是直接失败：原始文件、分段探测结果与哈希全部保留，人工填写容器
类型与偏移后可重试，重试失败也不会销毁任何既有证据。

## 技术约束

- C++20、CMake（>= 3.20）、`std::filesystem`
- 唯一外部依赖为 [libarchive](https://www.libarchive.org/)（运行库
  `libarchive13t64`，开发包 `libarchive-dev`）
- 其余能力（SHA-256、JSON、日志）均为仓库内源码，仅使用系统基础库

## 构建

```sh
cmake -S . -B build -DLIBARCHIVE_PREFIX=/path/to/libarchive/prefix
cmake --build build -j
ctest --test-dir build --output-on-failure
```

系统已安装 `libarchive-dev` 时可省略 `LIBARCHIVE_PREFIX`。该前缀目录需
包含 `include/archive.h` 与 `lib/libarchive.so`（本地解包 `-dev` 包即可，
无需 root）。

## 命令

```sh
fwctl ingest <firmware-file> [--store DIR] [--segment-size N]
fwctl retry  --case DIR --request FILE [--store DIR]
fwctl inspect --case DIR
fwctl list-formats
```

退出码：`0` 成功；`1` 参数错误；`2` IO 错误；`3` 未知格式已降级（证据已
留存，等待人工重试）；`4` 人工重试失败（先前证据保持不变）；`5` 案例不
存在。

## 未知格式降级流程

1. `ingest` 对文件做单次流式扫描：整体 SHA-256、按段 SHA-256（默认
   1 MiB，可 `--segment-size` 调整）以及全文件魔数签名扫描（支持跨读取
   块边界命中）。
2. 原始文件复制到案例目录 `original/firmware.bin`，写出 `manifest.json`
   与可人工编辑的 `retry_request.txt`，并追加 `events.log`。
3. libarchive 自动识别失败时不报错退出，而是以状态
   `unknown_pending_review` 降级，退出码 `3`。
4. 人工在 `retry_request.txt` 填写 `container_type` 与 `offset`（支持
   `0x` 十六进制）后执行 `retry`。
5. 每次重试生成独立的 `attempts/attempt_NNN/`，保存请求副本、请求哈希与
   解析结果；成功转 `recognized`，失败转 `retry_failed` 且退出码 `4`。

证据保全规则：

- 源代码中不存在任何 `remove`/`remove_all` 调用，原始文件只复制、不移动。
- 清单每次改写前先留下带时间戳与序号的唯一备份
  `manifest.<utc>-<N>.json.bak`，同秒多次重试也不会互相覆盖。
- 失败重试只新增 `attempts/` 记录与日志行，先前的原件、分段哈希、签名
  命中和历史尝试全部保持字节不变。

## 案例目录结构

```
evidence/fw-YYYYmmdd-HHMMSS-xxxx/
├── original/firmware.bin          # 原始文件原样副本
├── manifest.json                  # 哈希、分段、签名、尝试历史
├── manifest.<utc>-<N>.json.bak    # 每次清单变更前的历史版本
├── retry_request.txt              # 人工填写的容器类型与偏移
├── events.log                     # 仅追加的事件日志
└── attempts/
    ├── attempt_001/
    │   ├── retry_request.txt      # 当次请求副本
    │   └── result.txt             # 当次 libarchive 解析结果
    └── attempt_002/ ...
```

详见 [docs/unknown-format.md](docs/unknown-format.md)。
