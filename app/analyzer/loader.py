from __future__ import annotations

import json
from pathlib import Path

from .models import Vulnerability


def load_vulnerabilities(path: str | Path) -> list[Vulnerability]:
    """读取漏洞函数清单。

    清单字段：vuln_id、package、vulnerable_function、summary、package_version。
    package_version 仅作展示元数据，不参与可达性判定。
    """

    data = json.loads(Path(path).read_text(encoding="utf-8"))
    if not isinstance(data, list):
        raise ValueError("vulnerability manifest must be a JSON array")
    vulnerabilities: list[Vulnerability] = []
    for index, item in enumerate(data):
        missing = {"vuln_id", "package", "vulnerable_function"} - set(item)
        if missing:
            raise ValueError(f"vulnerability entry {index} missing fields: {sorted(missing)}")
        vulnerabilities.append(
            Vulnerability(
                vuln_id=str(item["vuln_id"]),
                package=str(item["package"]),
                vulnerable_function=str(item["vulnerable_function"]),
                summary=str(item.get("summary", "")),
                package_version=item.get("package_version"),
            )
        )
    return vulnerabilities


def load_entry_overrides(path: str | Path | None) -> list[str]:
    """读取可选的显式入口清单（全限定函数名数组）。"""

    if path is None:
        return []
    data = json.loads(Path(path).read_text(encoding="utf-8"))
    if not isinstance(data, list) or not all(isinstance(item, str) for item in data):
        raise ValueError("entry overrides must be a JSON array of qualified names")
    return data
