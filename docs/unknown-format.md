# 未知格式降级处理设计

## 背景

部分厂商在标准容器（tar/zip/7z 等）外再包一层私有头或填充，libarchive
无法在偏移 0 处识别。旧流程直接判定失败，固件无法入库，也没有留存可供
人工研判的材料。降级处理把“识别失败”变成“待人工复核的证据案例”。

## 入库阶段（ingest）

`src/ingest.cpp` 编排，`src/probe.cpp` 与 `src/archive_reader.cpp` 执行：

1. 流式读取一遍文件（64 KiB 块），同时计算：
   - 整体 SHA-256（`src/sha256.cpp`，FIPS 180-4 自实现，无 OpenSSL 依赖）；
   - 分段 SHA-256，默认每段 1 MiB；
   - 魔数签名命中（gzip、xz、zstd、zip、7z、rar、squashfs、U-Boot、
     FDT、ELF、Mach-O 等），保留前 64 条命中及绝对偏移，跨块边界可检测。
2. 建立案例目录并复制原件，随后让 libarchive 以全格式 + 全过滤链自动
   识别；识别结果（成功或失败）都作为 `attempt_000` 写入清单。
3. 识别成功：状态 `recognized`，退出码 0；失败：状态
   `unknown_pending_review`，退出码 3，输出重试指引。

## 人工重试（retry）

`retry_request.txt` 为简单的 `key=value` 文本，支持 `#` 注释：

```
container_type=tar
offset=0x100
note=厂商私有头 256 字节后接 gzip tar
```

- `container_type` 取值见 `fwctl list-formats`，大小写与空格不敏感。
- `offset` 接受十进制或 `0x` 十六进制；读取时先 `fseek` 到该偏移，再以
  流式回调交给 libarchive，因此大文件无需整体载入内存。
- 指定类型时只启用对应 format 支持，过滤链（gzip/xz/zstd 等）仍全部
  启用，避免人工类型与压缩格式耦合。

## 证据不变量

1. 原件只写一次：`original/firmware.bin` 通过 `copy_file(...,
   skip_existing)` 建立，后续流程只读该文件。
2. 全仓库无 `std::filesystem::remove`/`remove_all`，不存在删除证据的
   代码路径。
3. 每次重试新建 `attempts/attempt_NNN/`，内含请求副本、请求 SHA-256 与
   `result.txt`；目录序号单调递增，永不复用。
4. 清单更新采用“先备份后原子替换”：备份名带 UTC 时间戳与递增序号，
   同秒内多次重试也唯一；新清单经临时文件 `rename` 落地。
5. 重试失败时状态转 `retry_failed`、退出码 4，但除新增尝试记录、日志行
   与清单版本外，任何既有文件的字节都不变化（由
   `tests/failed_retry_preserves_evidence.sh` 校验）。

## 清单 schema（摘要）

```json
{
  "schema_version": 1,
  "case_id": "fw-20261201-020912-94e6",
  "state": "recognized",
  "source": { "size_bytes": 414, "sha256": "...", "preserved_path": "original/firmware.bin" },
  "probe": {
    "segment_size_bytes": 1048576,
    "segments": [{ "index": 0, "offset": 0, "length": 414, "sha256": "..." }],
    "signature_hits": [{ "offset": 256, "signature": "gzip" }]
  },
  "manual_review": { "container_type": "tar", "offset": 256, "operator_note": "..." },
  "attempts": [ { "attempt_id": "attempt_000", "result": "failed" },
                { "attempt_id": "attempt_001", "result": "recognized" } ]
}
```

## 测试

`tests/` 下 8 个 shell 端到端测试通过 CTest 驱动，覆盖：SHA-256 已知
答案、标准容器入库、未知格式降级、带偏移人工重试、失败重试证据保全、
分段哈希正确性、格式清单与请求校验。
