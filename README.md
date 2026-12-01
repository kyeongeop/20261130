# firmware-diff

面向固件发布前检查的双版本差分工具。使用 C++20、`std::filesystem`
和 libarchive 实现，只依赖系统基础库与仓库内源码。

## 功能

- 以相对路径为准，比较新增、删除、内容替换、权限变化和符号链接目标变化。
- 目录输入递归扫描，不跟随镜像中的符号链接。
- 归档输入由 libarchive 流式读取，支持 tar、zip、gzip、bzip2、xz、
  zstd 等常见格式。
- 对归档条目按解压后的内容计算 SHA-256。压缩时间戳或压缩参数变化
  不会误报为固件内容变化。
- 普通文件、单文件压缩镜像和归档条目均不整体载入内存。内容比较按
  固定大小块流式读取，只报告变化区间和两端块摘要。
- 支持人类可读文本和稳定 JSON 两种报告。

## 构建

需要 C++20 编译器、CMake 3.20 及以上版本，以及 libarchive 开发文件。

```sh
cmake -S . -B build -G Ninja -DCMAKE_BUILD_TYPE=Release
cmake --build build
ctest --test-dir build --output-on-failure
```

如果 libarchive 不在系统默认路径，可传入
`-DCMAKE_PREFIX_PATH=/path/to/prefix`。

## 使用

```sh
firmware-diff OLD NEW
firmware-diff --json OLD NEW
firmware-diff --block-size 4096 OLD NEW
```

`OLD` 和 `NEW` 可以是目录、归档或单个固件文件。比较路径相对于输入根，
输入根自身的名字和目录权限不参与比较。

退出码：

- `0`：两版一致。
- `1`：存在差异。
- `2`：参数、读取或格式错误。

## 文本报告

```text
firmware diff
old: old/
new: new/
summary: added=1 deleted=1 replaced=1 permissions=1 symlinks=1
ADDED add.txt
  type=file mode=0644 size=4 sha256=...
REPLACED bin/blob
  sha256: <old> -> <new>
  changed_blocks: 1
  BLOCK offset=70000 old=7 new=7 old_sha256=... new_sha256=...
PERMISSIONS bin/app
  permissions: 0755 -> 0700
SYMLINK libfoo.so
  target: libfoo.so.1 -> libfoo.so.2
DELETED delete.txt
  type=file mode=0644 size=4 sha256=...
```

`REPLACED` 表示类型或文件内容发生变化。一个路径可以同时带有权限变化，
此时 JSON 的 `permissions_changed` 为 `true`，汇总中的
`permissions` 也计一次。只有权限变化时主类别为 `PERMISSIONS`。

## JSON 报告

顶层字段为 `old_source`、`new_source`、`summary` 和 `changes`。每个变化
包含：

- `path`、`kind`。
- `content_changed`、`permissions_changed`、`symlink_changed`、
  `type_changed`。
- `old`/`new` 条目；新增时 `old` 为 `null`，删除时 `new` 为 `null`。
- `blocks`，元素包含 `offset`、`old_size`、`new_size`、`old_sha256`
  和 `new_sha256`。插入或删除造成的空侧摘要为空字符串。

条目元数据包含 `type`、数值 `permissions`、八进制 `mode`、`size`、
`sha256` 和 `link_target`。`sha256` 对文件是原始内容，对归档条目是解压
后的内容；目录和链接为空。

## 比较边界

- 归档按条目路径比较。重复条目路径会被拒绝，避免歧义。
- 归档条目的修改时间、属主和扩展属性不参与比较；文件类型、权限、
  符号链接目标和内容参与比较。
- 目录输入中的硬链接按普通文件处理；归档中的硬链接按链接目标比较。
- 路径会统一为 `/` 分隔并去除前导 `./`，绝对路径会转为相对路径，
  包含父目录穿越的归档路径会被拒绝。
- 内容变化块以 `--block-size` 指定的边界对齐。每个块内部会再裁掉
  相同前缀和后缀，因此只替换少量字节时可以得到精确区间。

## 代码结构

- `include/firmware_diff/firmware_diff.h`：公共数据模型与比较 API。
- `src/image.cpp`：目录、归档、单文件镜像扫描和流式内容读取。
- `src/diff.cpp`：路径归并、变化分类和分块内容比较。
- `src/sha256.cpp`：无外部依赖的流式 SHA-256。
- `src/json.cpp`：文本和 JSON 渲染。
- `src/main.cpp`：命令行参数和退出码。
- `tests/test_diff.cpp`：目录、归档、权限、链接、分块和报告测试。
