# 固件镜像签名验证

这是固件清点与发布系统的“镜像签名验证”实现入口。验证器以 C++20 编写，
只使用系统基础运行库和本仓库源码：

- C++20 标准库、`std::filesystem`
- 系统 `libarchive`（流式读取归档）
- 系统 OpenSSL 3 CLI（CMS/X.509/证书链）

公开入口为 `include/firmware_verifier/verifier.hpp` 中的
`firmware_verifier::verify_firmware()`；命令行程序为 `firmware-verify`。
清点或发布服务可以直接链接 `firmware_verifier` 静态库，也可以调用 CLI 并读取
JSON 结果。

## 构建与测试

依赖：CMake 3.20+、支持 C++20 的编译器、libarchive 运行库、OpenSSL CLI。
若系统未安装 libarchive 开发头文件，CMake 会使用仓库内的最小 ABI 声明头，
仍链接系统 `libarchive`，不会下载或捆绑第三方实现。

```bash
cmake -S . -B build -DCMAKE_BUILD_TYPE=Release
cmake --build build -j
ctest --test-dir build --output-on-failure
```

安装：

```bash
cmake --install build --prefix /usr/local
```

## 使用

验证已签名清单归档：

```bash
firmware-verify firmware-release.tar \
  --trust vendor-root-ca.pem \
  --json verification.json \
  --html verification.html
```

验证“原始镜像 + detached CMS 签名”。签名未通过 `--signature` 指定时，会依次查找
`<image>.p7s`、`<image>.sig`、同名 `.p7s` 和同名 `.sig`：

```bash
firmware-verify firmware.bin \
  --signature firmware.bin.p7s \
  --trust vendor-root-ca.pem \
  --json -
```

`--json -` 或 `--html -` 将报告写到标准输出。`--at` 可以固定验证时钟，用于复现
历史签发记录的检查：

```bash
firmware-verify release.tar --trust root.pem \
  --at 2026-12-01T08:00:00Z --json report.json
```

## 签名归档契约

归档格式可为 tar、tar.gz、zip 等 libarchive 可读取的格式。归档根目录约定：

```text
manifest.json       被 CMS 签名的完整 JSON 清单
signature.p7s       manifest.json 的 detached CMS 签名（DER 或 PEM）
firmware.bin        镜像或任意发布负载
...                 所有其他普通文件都必须被清单覆盖
```

也接受 `signature.cms` 或 `signature.sig`，但三者只能出现一个。

`manifest.json` 示例：

```json
{
  "format": "firmware-manifest/v1",
  "product": "edge-router",
  "version": "1.2.3",
  "signed_at": "2026-12-01T03:20:30Z",
  "files": [
    {
      "path": "firmware.bin",
      "size": 1048576,
      "sha256": "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
    }
  ]
}
```

`format`、`files`、`files[].path`、`files[].size`、`files[].sha256` 为必填字段。
`product`、`version`、`signed_at` 为可选的报告字段；存在 `signed_at` 时，它将与
CMS `signingTime` 做容差检查。

## 验证规则

验证结果包含以下逐项检查：

1. `signature_present`：归档内或镜像旁是否存在签名。
2. `signature_integrity`：CMS 结构、签名者数量、摘要算法、`messageDigest`、
   `signingTime` 属性和密码学签名是否有效。
3. `signature_coverage`：CMS 必须覆盖完整清单（或完整原始镜像）；清单必须与归档
   内所有普通负载文件一一对应，不允许遗漏、多余或重复条目。
4. `image_digest`：每个负载的声明大小、SHA-256 必须与实际文件一致；CMS
   `messageDigest` 必须与清单完整字节的 SHA-256 一致。
5. `certificate_chain`：使用显式提供的 `--trust` 文件或目录，在
   CMS `signingTime` 时刻验证签名证书到受信任根的完整链。
6. `signing_time`：`signingTime` 必须存在、可解析、不在验证时钟未来（允许
   `--skew` 秒偏差）；若清单含 `signed_at`，两者需在容差内一致。

签名验证使用 `openssl cms -verify -noverify` 先独立完成内容与签名检查，再使用
`openssl verify -attime <signingTime>` 独立完成证书链检查。这样可稳定区分
“签名本身无效”和“签名有效但证书不受信任”。

## 结果与退出码

| 判定 | 退出码 | 含义 |
| --- | ---: | --- |
| `valid` | 0 | 所有检查通过 |
| `missing_signature` | 2 | 未找到签名、签名路径不存在或缺失签名成员 |
| `invalid_signature` | 3 | CMS 无效、内容被篡改、清单覆盖不完整、摘要不符或签发时间无效 |
| `untrusted` | 4 | 密码学签名和内容检查通过，但证书链不能链到给定信任库 |
| `error` | 1 | 参数、I/O 或内部错误 |

JSON 报告字段包括 `verdict`、`exit_code`、`checks[]`、`files[]`、签名者证书信息、
信任库 SHA-256、包 SHA-256、签发/验证时间和诊断信息。HTML 报告是自包含单文件，
按状态显示绿色、红色、紫色或黄色结论，并展开检查证据，适合清点页面直接嵌入或
作为发布附件归档。

## 安全边界

- 验证过程不把归档内容解压到磁盘；`manifest.json` 和签名有大小上限，负载以流式
  SHA-256 读取。
- 拒绝绝对路径、`..`、反斜杠路径、重复归档条目、符号链接和特殊文件。
- CMS 必须恰好包含一个签名者和一个已签名 `signingTime`；摘要算法限定为 SHA-256。
- 只信任显式传入的 CA 文件或目录，不使用系统默认 CA 回退。
- 当前版本不主动下载 CRL/OCSP；证书链检查不包含在线吊销查询。发布系统如需强制
  吊销策略，应在受控环境中把 CRL 并入 `openssl verify` 策略，或在上层调用前完成。
