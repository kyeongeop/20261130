"""Normalized advisory model shared by all importers."""

from __future__ import annotations

from dataclasses import dataclass, field
from enum import StrEnum
from typing import Any


class Severity(StrEnum):
    NONE = "NONE"
    LOW = "LOW"
    MEDIUM = "MEDIUM"
    HIGH = "HIGH"
    CRITICAL = "CRITICAL"
    UNKNOWN = "UNKNOWN"


SEVERITY_RANK: dict[Severity, int] = {
    Severity.NONE: 0,
    Severity.UNKNOWN: 0,
    Severity.LOW: 1,
    Severity.MEDIUM: 2,
    Severity.HIGH: 3,
    Severity.CRITICAL: 4,
}


@dataclass(frozen=True, slots=True)
class RawRecord:
    source: str
    source_uid: str
    payload: dict[str, Any]
    content_hash: str


@dataclass(frozen=True, slots=True)
class NormalizedRange:
    ecosystem: str
    events: list[dict[str, str]]
    raw_constraint: str | None = None
    range_type: str = "ECOSYSTEM"


@dataclass(frozen=True, slots=True)
class NormalizedPackage:
    purl: str
    ecosystem: str
    name: str
    namespace: str | None = None
    ranges: list[NormalizedRange] = field(default_factory=list)


@dataclass(frozen=True, slots=True)
class NormalizedReference:
    url: str
    kind: str = "WEB"


@dataclass(frozen=True, slots=True)
class NormalizedAdvisory:
    source: str
    source_uid: str
    cve_id: str | None
    title: str | None
    summary: str | None
    severity: Severity
    cvss_score: float | None
    cvss_vector: str | None
    cvss_version: str | None
    packages: list[NormalizedPackage]
    references: list[NormalizedReference]
    raw: RawRecord

    @property
    def canonical_key(self) -> tuple[str, str]:
        if self.cve_id:
            return ("CVE", self.cve_id.upper())
        return (self.source.upper(), self.source_uid)
