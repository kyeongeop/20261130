# 固件审核报告发布系统

本仓库提供固件清点与发布系统的“审核报告发布”入口：
`fw-audit-report`。它读取固件镜像或目录树，生成包含镜像摘要、组件清单、
启动链、高风险权限和未解决 unknown 项的审核报告，并以只追加版本的
方式交付给设备团队。

实现使用 C++20、CMake、`std::filesystem` 和 libarchive。运行时只依赖
系统基础库、libarchive 与仓库内源码；不需要网络服务或其他第三方库。

## 构建

```sh
cmake -S . -B build -DCMAKE_BUILD_TYPE=Release
cmake --build build -j
ctest --test-dir build --output-on-failure
```

Linux 发行版通常只需要安装 libarchive 运行时库。若系统提供
`libarchive-dev`，CMake 会优先使用其头文件；仓库内的
`src/archive_compat.hpp` 也支持仅安装 `libarchive.so.13` 的环境。

## 发布报告

```sh
./build/fw-audit-report publish \
  --image firmware.tar \
  --store ./reports \
  --report-id demo-device \
  --audit-input audit-findings.json \
  --auditor audit-team
```

`--image` 可以是 libarchive 可读取的归档（tar、cpio、zip 等，含压缩
过滤器），也可以是固件目录树。默认 `report-id` 是镜像 SHA-256；建议在
同一设备的连续审核中使用稳定的 `--report-id`。

发布成功后会打印报告路径、版本与报告 SHA-256。`--json` 可输出机器可读的
发布结果：

```sh
./build/fw-audit-report publish --image firmware.tar --store ./reports \
  --report-id demo-device --json
```

## 目录与冻结语义

```text
reports/
  demo-device/
    .publish.lock
    v0001/
      report.json
      report.md
      publication.json
    v0002/
      ...
```

- 每次执行 `publish` 都在独占锁内选择下一个版本号，先写隐藏暂存目录，再
  原子改名为 `vNNNN`。
- 已发布版本、报告与 Markdown 文件均设为只读；工具没有 `--force`，也不会
  覆盖任何既有版本。
- `report.json` 的结论由 `conclusion`、`conclusion_rationale`、
  `conclusion_sha256` 和内容数组共同封存。
- `publication.json` 保存报告与 Markdown 的 SHA-256，并通过 `previous`
  指向前一版本的报告摘要，形成可验证的版本链。
- 重新审核（即使镜像内容完全相同）会创建 `v0002`、`v0003` 等新版本。
  修正审核结论必须发布新版本，不能改写旧报告。

默认目录为 `reports/<report-id>/vNNNN/`。若 `--report-id` 缺省，则
`<report-id>` 为镜像 SHA-256。

## 审核输入

`--audit-input` 接收审核阶段产出的 JSON。所有字段均可选：

```json
{
  "auditor": "audit-team",
  "completed_at": "2026-12-01T08:30:00Z",
  "conclusion": "needs_review",
  "rationale": "Bootloader signature task FW-42 is still open",
  "note": "Hand off to device integration team",
  "device": {
    "vendor": "Example",
    "model": "DevKit-1",
    "build": "2026.12"
  },
  "components": [
    {
      "name": "openssl",
      "path": "/usr/lib/libssl.so.3",
      "type": "library",
      "version": "3.0.13",
      "license": "Apache-2.0"
    }
  ],
  "boot_chain": [
    {
      "stage": 10,
      "role": "bootloader",
      "artifact": "/boot/u-boot.img",
      "sha256": "...",
      "verified": true,
      "evidence": "Signed by production key"
    }
  ],
  "high_risk_permissions": [
    {
      "path": "/usr/sbin/custom-helper",
      "issue": "setuid",
      "severity": "high",
      "detail": "Audited setuid binary",
      "recommendation": "Remove setuid or document the trust boundary"
    }
  ],
  "unresolved_unknowns": [
    {
      "id": "FW-42",
      "severity": "medium",
      "description": "Bootloader signature provenance not independently verified",
      "path": "/boot/u-boot.img"
    }
  ]
}
```

`unknowns` 是 `unresolved_unknowns` 的别名。标记为 `resolved` 或 `closed`
的 unknown 不会进入未解决清单。

若没有显式 `conclusion`，系统使用保守规则：存在 `critical` 风险或
unknown 时为 `rejected`；存在任何高风险权限或未解决 unknown 时为
`needs_review`；否则为 `approved`。

## 自动清点

归档镜像会输出每个条目的路径、类型、mode、大小和 SHA-256，并检测：

- dpkg/opkg `status` 中的软件包及其版本、架构。
- os-release 中的操作系统组件。
- 启动引导配置、内核、initramfs、rootfs 元数据和 init 入口。
- setuid、setgid、可写可执行文件、world-writable 普通文件、文件 capability
  和特殊设备节点。
- 路径穿越、绝对路径、重复条目、无法读取的归档头/数据等未解决 unknown。

目录镜像使用确定性的内容树摘要
（`content-tree-sha256-v1`）；归档镜像使用原始文件字节的 SHA-256。

## 查询与校验

```sh
# 列出版本
./build/fw-audit-report list --store ./reports

# 查看最新版本 JSON / Markdown
./build/fw-audit-report show --store ./reports --report-id demo-device
./build/fw-audit-report show --store ./reports --report-id demo-device \
  --version 1 --markdown

# 校验所有报告、版本链与结论摘要
./build/fw-audit-report verify --store ./reports
```

`verify` 会检查报告与 Markdown 的 SHA-256、冻结标记、版本连续性、
前序版本摘要以及 `conclusion_sha256`。失败时返回退出码 3。

退出码：`0` 成功，`1` 运行/IO 错误，`2` 参数错误，`3` 校验失败。

## 报告字段

核心字段稳定为：

- `image.sha256`、`image.size_bytes`、`image.format`
- `components[]`
- `boot_chain[]`
- `high_risk_permissions[]`
- `unresolved_unknowns[]`
- `conclusion`、`conclusion_rationale`、`conclusion_sha256`
- `version`、`published_at`、`frozen`、`previous`

所有已发布报告都保留原始结论和证据；版本号只增不减。
