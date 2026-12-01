# 固件镜像解包与索引

本仓库提供固件清点与发布系统使用的“镜像解包与索引”实现入口。程序扫描固件镜像中的已知分段，识别压缩、归档、文件系统、可执行文件和常见固件容器格式，再通过 libarchive 递归展开可读归档，输出带来源偏移的 JSON 路径索引。

## 能力

- 镜像分段：按文件签名定位独立分区、压缩流和归档；连续压缩流按实际流边界拆分。
- 格式识别：gzip、xz、bzip2、zstd、lz4、lzma、zip、7z、rar、tar、cpio、squashfs、ext2/3/4、cramfs、romfs、F2FS、EROFS、ISO9660、Btrfs、UBI/UBIFS、JFFS2、Android sparse/boot、uImage、DTB、ELF、UEFI FV 等。
- 路径索引：归档成员展开为虚拟路径，并生成 `path_index`，无需下载整包即可按路径定位。
- 分层溯源：每层记录相对父层解码流或原始镜像的 `offset`、`size`、`anchor_offset`，并带完整 `provenance` 链。
- 损坏隔离：某个分段解析失败时只把该层标记为 `failed`，后续分段继续扫描和索引。
- 嵌套展开：归档中的归档/压缩流继续递归，最大层数和单成员保留大小可配置。

## 构建

只依赖 C++20 工具链、CMake、`std::filesystem` 和系统 libarchive：

```bash
cmake -S . -B build -DCMAKE_BUILD_TYPE=Release
cmake --build build -j
ctest --test-dir build --output-on-failure
```

Ubuntu/Debian 上缺少开发头文件时安装 `libarchive-dev`。

## 使用

```bash
# 默认输出到 stdout
./build/fwimage-index firmware.bin > firmware.index.json

# 也可使用显式命令并写入文件
./build/fwimage-index index firmware.bin --output firmware.index.json

# 紧凑 JSON、限制嵌套层数、关闭嵌套扫描
./build/fwimage-index scan firmware.bin --compact --max-depth 4
./build/fwimage-index firmware.bin --no-embedded
```

等价入口还有 `build/fwindex`。退出码 `0` 表示索引已生成；单个层失败不导致非零退出。参数或 I/O 错误返回 `2`。

## 索引结构

顶层字段：

- `schema`：固定为 `fwimage-index/v1`。
- `image`：输入路径与总大小。
- `summary`：段、层、文件、目录、链接、失败层、已识别但不可枚举层和未识别字节统计。
- `segments`：所有顶级分段（`parent_id == null`）。
- `layers`：所有层，包括嵌套层。
- `entries`：所有归档成员。
- `path_index`：`虚拟路径 -> entry ID 数组`，同一路径出现多次时保留全部 ID。

层的核心字段：

```json
{
  "id": "L000002",
  "parent_id": "L000001",
  "container_entry_id": "E000001",
  "path": "/inner.tar.gz",
  "format": {
    "name": "tar",
    "category": "archive",
    "compression": "gzip",
    "chain": ["gzip", "tar"]
  },
  "source": {
    "parent_layer_id": "L000001",
    "offset": 512,
    "size": 123,
    "image_offset": null,
    "anchor_offset": 0,
    "provenance": [
      {"layer_id": "L000001", "offset": 0, "size": 3072},
      {"layer_id": "L000002", "offset": 512, "size": 123}
    ]
  },
  "status": "ok",
  "error": null
}
```

偏移含义：

- `source.offset`：该层在直接父层**解码后内容**中的起始偏移。顶级层相对原始镜像。
- `source.size`：分段或层大小；压缩流使用 libarchive 报告的已消费输入字节数。
- `source.image_offset`：仅当层数据在原始镜像中可直接寻址时给出；压缩层内部通常为 `null`。
- `source.anchor_offset`：所在顶级分段在原始镜像中的物理起点。
- `anchor_offset` 与 `provenance` 一起保留跨压缩/归档层的完整来源链。
- 归档成员的 `offset` 是成员头在层解码流中的位置，`data_offset` 是成员数据起点。

路径命名：

- 顶层第一个可识别分段挂载到 `/`。
- 后续顶级分段挂载到 `/@0x<镜像偏移>`。
- 嵌套归档挂载到其成员路径，如 `/inner.tar/root.txt`。
- 成员内非零偏移的嵌套段使用 `/member@0x<层内偏移>`。

## 状态语义

- `ok`：层已成功解析；普通压缩流也算可读。
- `partial`：部分成员读取异常，但层结构与已发现成员保留。
- `failed`：该层损坏或归档读取失败；不会中断其他分段。`error` 给出 libarchive 错误。
- `identified`：签名和格式已识别，但 libarchive 不提供该文件系统的路径枚举，例如 ext4、squashfs；层仍保留偏移和格式。

## 代码入口

- `include/fwindex/indexer.hpp`：`build_index(...)` 公共 API。
- `include/fwindex/formats.hpp`：签名识别与分段探测。
- `include/fwindex/json.hpp`：索引 JSON 序列化。
- `src/main.cpp`：CLI 入口。

测试在 `tests/test_main.cpp`，覆盖签名识别、连续分段、ZIP 中央目录边界、损坏隔离、嵌套层溯源、嵌套失败互不影响和文件系统识别。
