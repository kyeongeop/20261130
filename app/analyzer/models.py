from __future__ import annotations

from dataclasses import dataclass, field
from enum import Enum


class Verdict(str, Enum):
    """调用可达性的三级结论。"""

    REACHABLE = "reachable"
    UNREACHABLE = "unreachable"
    UNKNOWN = "unknown"


class EdgeKind(str, Enum):
    """调用边的解析方式，决定一条边能否用于可达性证明。"""

    INTERNAL = "internal"
    EXTERNAL = "external"
    UNRESOLVED = "unresolved"


@dataclass(frozen=True)
class QualifiedName:
    """项目内函数的全限定名，如 sample_shop.orders.place_order。"""

    module: str
    func: str

    @property
    def full(self) -> str:
        return f"{self.module}.{self.func}"

    def __str__(self) -> str:
        return self.full


@dataclass
class CallNode:
    qname: QualifiedName
    file: str
    lineno: int
    is_entry: bool = False
    entry_reasons: list[str] = field(default_factory=list)


@dataclass(frozen=True)
class CallEdge:
    """caller -> callee。

    internal: callee 已解析为项目内函数，可沿边继续追踪；
    external: callee 已解析为第三方/标准库函数，追踪在项目边界终止；
    unresolved: 动态分派等无法静态解析的调用，只能产生“未知”。
    """

    caller: str
    callee: str
    kind: EdgeKind
    file: str
    lineno: int


@dataclass(frozen=True)
class Vulnerability:
    """漏洞函数清单中的一条记录。

    只承载漏洞与函数的对应关系，不含任何“是否可达”的结论；
    版本号仅作为元数据，绝不单独用于判定可达性。
    """

    vuln_id: str
    package: str
    vulnerable_function: str
    summary: str = ""
    package_version: str | None = None


@dataclass
class TriageResult:
    vuln: Vulnerability
    verdict: Verdict
    reason: str
    matched_call_sites: list[CallEdge] = field(default_factory=list)
    paths: list[list[CallEdge]] = field(default_factory=list)

    def to_dict(self) -> dict:
        return {
            "vuln_id": self.vuln.vuln_id,
            "package": self.vuln.package,
            "package_version": self.vuln.package_version,
            "vulnerable_function": self.vuln.vulnerable_function,
            "summary": self.vuln.summary,
            "verdict": self.verdict.value,
            "reason": self.reason,
            "matched_call_sites": [
                {
                    "caller": edge.caller,
                    "callee": edge.callee,
                    "file": edge.file,
                    "lineno": edge.lineno,
                }
                for edge in self.matched_call_sites
            ],
            "paths": [
                [
                    {
                        "caller": edge.caller,
                        "callee": edge.callee,
                        "kind": edge.kind.value,
                        "file": edge.file,
                        "lineno": edge.lineno,
                    }
                    for edge in path
                ]
                for path in self.paths
            ],
        }
