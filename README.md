# 20261130

Repository initialized for 20261130.

## fwcompare — 固件组件清点与基线比对

发布审核工具：从固件中提取可识别组件及其版本，与本地基线比较，
输出升级、降级、缺失和未知（另附新增/未变更）。**无法可靠识别版本
的组件一律归入“未知”，绝不猜测版本。**

### 构建

依赖：C++20 编译器、CMake ≥ 3.20、系统 libarchive 运行库。
若系统未安装 libarchive 开发头文件，自动回退到
`third_party/archive.h` 中的最小声明（实现仍来自系统共享库）。

```sh
cmake -B build -S .
cmake --build build
cd build && ctest --output-on-failure
```

### 使用

```sh
fwcompare <固件> --baseline baseline.json [--json report.json] \
          [--max-file-size <字节数>]
```

- `<固件>`：解包后的 rootfs 目录，或固件归档
  （tar/tar.gz/cpio/zip 等，经 libarchive 流式读取）。
- 退出码：`0` 正常；`2` 存在降级/缺失/未知项；`1` 运行错误。

基线格式（`examples/baseline.json`）：

```json
{"components": [{"name": "busybox", "version": "1.35.0"}]}
```

### 组件识别来源（按可信度从高到低合并去重）

- **清单**：`manifest.json` / `*.manifest.json`（JSON
  `{"components":[...]}`），`MANIFEST` / `*.manifest`
  （每行 `name version` 或 `name=version`）。
- **包元数据**：opkg/dpkg `status` 数据库、apk
  `lib/apk/db/installed`，以及镜像内的 `.ipk` / `.opk` / `.deb`
  包文件（解出 control 字段）。
- **二进制特征**：仅识别明确的版本横幅（如 `BusyBox v1.36.1`、
  `OpenSSL 3.0.13`、`Linux version 6.1.0`、`dropbear_2022.83` 等）；
  含完整版本号的 SONAME（`libfoo.so.1.2.3`）。
- **仅文件名**：已知可执行文件（如 `sbin/udhcpc`）存在但无版本
  证据时，版本留空并归入“未知”。

### 报告分类

- `UPGRADED` / `DOWNGRADED`：固件版本高于 / 低于基线。
- `MISSING`：基线中有、固件中未找到。
- `UNKNOWN`：组件存在但无可靠版本证据。
- `ADDED` / `UNCHANGED`：基线外新增 / 与基线一致（参考项）。
