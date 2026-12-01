# fwperm — 固件文件权限查询

固件清点与发布系统的“文件权限查询”子系统，用于在固件审计中快速定位
setuid/setgid/sticky 程序、全局可写配置、异常 owner/group，并支持从查询结果
直接跳转到文件在原始镜像中的字节偏移。

实现全部位于本仓库，技术栈：C++20、CMake、`std::filesystem`、libarchive，
仅依赖系统基础库与仓库内源码（自带极简 JSON 实现，无第三方 C++ 依赖）。

## 功能

- 扫描目录树或归档镜像（tar / tar.gz / tar.xz / tar.zst / cpio / zip / ar /
  deb / ipk / apk 等 libarchive 支持的格式）。
- 递归展开嵌套归档，层级以 `外层!内层` 表示，深度可配置。
- 记录每个条目的路径、类型、权限位、uid/gid、owner/group 名、大小、mtime、
  来源层、归档格式，以及 header/data 在镜像中的偏移。
- 组合筛选：路径 glob、路径子串、owner（名称或 uid）、group（名称或 gid）、
  来源层、文件类型、特殊位（setuid/setgid/sticky）、模式位、全局可写、
  是否具备可寻址原始偏移。同字段多次取值为 OR，不同字段之间为 AND。
- `jump` 按条目 ID 打开来源镜像并 hexdump 原始 header 或 payload，
  可直接打印等价 `dd` 命令；压缩流仅给出逻辑偏移并明确提示不可 seek。
- 嵌套归档在索引旁的缓存目录中保留解压副本，保证深层条目同样可跳转。
- 索引为 JSONL（首行元数据 + 每行一个条目），便于审计留档与机器处理。

## 构建

需要 C++20 编译器、CMake 与 libarchive 开发文件（`archive.h`）。

```bash
cmake -S . -B build
cmake --build build -j
ctest --test-dir build --output-on-failure
```

若系统没有 libarchive 开发包，可将解包后的前缀传给 CMake：

```bash
cmake -S . -B build -DFWPERM_LIBARCHIVE_ROOT=/path/to/prefix/usr
# 或 export FWPERM_LIBARCHIVE_ROOT=/path/to/prefix/usr
```

## 使用

```bash
# 1. 清点一个或多个根（目录或镜像），生成索引
fwperm scan --index fwperm-index.jsonl rootfs.tar rootfs.cpio ./rootfs

# 2. 组合查询
fwperm query --index fwperm-index.jsonl --special setuid,setgid
fwperm query --index fwperm-index.jsonl --world-writable-no-sticky
fwperm query --index fwperm-index.jsonl --owner root --group shadow
fwperm query --index fwperm-index.jsonl --path '*.conf' --mode-all 0002
fwperm query --index fwperm-index.jsonl --layer rootfs.tar --type symlink
fwperm query --index fwperm-index.jsonl --raw-only --json

# 3. 列出所有来源层
fwperm layers --index fwperm-index.jsonl

# 4. 跳转到原始镜像偏移（header 默认，--data 跳到 payload）
fwperm jump --index fwperm-index.jsonl 42 --data --dd --length 256
```

## 偏移语义

- 未压缩 tar/cpio/zip/ar：`header_offset`/`data_offset` 为镜像文件内的真实
  字节偏移，已对 tar（512 字节头）、cpio newc（变长头）、zip（本地文件头）
  验证，可用 `dd if=镜像 bs=1 skip=偏移` 精确定位。
- gzip/xz/zstd 等压缩流：libarchive 报告的是解压后的逻辑位置，条目标记
  `raw_offset_valid=false`，`jump` 会拒绝读取并说明原因，避免给出错误偏移。
- 嵌套归档：扫描时解压到 `<索引>.cache/layer-N/`，条目 `source` 指向缓存
  文件，因此深层条目的偏移仍然可跳转。

## 目录结构

- `include/fwperm/`、`src/`：核心库与 `fwperm` 命令行入口。
- `tests/unit_tests.cpp`：权限位渲染、glob、过滤器、JSON 单测。
- `tests/integration.sh`：构造含 setuid/setgid/sticky/全局可写/符号链接/
  嵌套归档的固件夹具，覆盖扫描、组合筛选、偏移跳转全链路。
