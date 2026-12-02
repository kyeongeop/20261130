"""Severity normalization and CVSS v3 base scoring."""

from __future__ import annotations

import math

from app.models import SEVERITY_RANK, Severity


_LABEL_TO_SEVERITY: dict[str, Severity] = {
    "critical": Severity.CRITICAL,
    "严重": Severity.CRITICAL,
    "致命": Severity.CRITICAL,
    "紧急": Severity.CRITICAL,
    "high": Severity.HIGH,
    "高危": Severity.HIGH,
    "medium": Severity.MEDIUM,
    "moderate": Severity.MEDIUM,
    "中危": Severity.MEDIUM,
    "low": Severity.LOW,
    "低危": Severity.LOW,
    "none": Severity.NONE,
    "无": Severity.NONE,
    "info": Severity.NONE,
    "informational": Severity.NONE,
    "unknown": Severity.UNKNOWN,
    "未知": Severity.UNKNOWN,
}

_LEGAL_METRICS: dict[str, tuple[str, ...]] = {
    "AV": ("N", "A", "L", "P"),
    "AC": ("L", "H"),
    "UI": ("N", "R"),
    "S": ("U", "C"),
    "C": ("H", "L", "N"),
    "I": ("H", "L", "N"),
    "A": ("H", "L", "N"),
}


def severity_from_label(label: str | None) -> Severity:
    if not label:
        return Severity.UNKNOWN
    return _LABEL_TO_SEVERITY.get(label.strip().casefold(), Severity.UNKNOWN)


def severity_from_score(score: float) -> Severity:
    if score <= 0.0:
        return Severity.NONE
    if score < 4.0:
        return Severity.LOW
    if score < 7.0:
        return Severity.MEDIUM
    if score < 9.0:
        return Severity.HIGH
    return Severity.CRITICAL


def pick_highest(severities: list[Severity]) -> Severity:
    known = [item for item in severities if item != Severity.UNKNOWN]
    if not known:
        return Severity.UNKNOWN
    return max(known, key=SEVERITY_RANK.__getitem__)


def cvss_version_of(vector: str) -> str | None:
    head, _, rest = vector.partition("/")
    if not rest:
        return None
    if head.startswith("CVSS:3."):
        return head.removeprefix("CVSS:")
    if head in {"AV:N", "AV:A", "AV:L", "AV:P"}:
        return "2.0"
    return None


def cvss_v3_score(vector: str) -> float | None:
    """Calculate a CVSS v3.0/v3.1 base score, or return ``None`` if invalid."""
    metrics = _parse_v3_vector(vector)
    if metrics is None:
        return None

    av = {"N": 0.85, "A": 0.62, "L": 0.55, "P": 0.2}[metrics["AV"]]
    ac = {"L": 0.77, "H": 0.44}[metrics["AC"]]
    ui = {"N": 0.85, "R": 0.62}[metrics["UI"]]
    scope_changed = metrics["S"] == "C"
    pr_table = (
        {"N": 0.85, "L": 0.68, "H": 0.50}
        if scope_changed
        else {"N": 0.85, "L": 0.62, "H": 0.27}
    )
    pr = pr_table[metrics["PR"]]

    impact_cia = {"H": 0.56, "L": 0.22, "N": 0.0}
    isc_base = 1 - (
        (1 - impact_cia[metrics["C"]])
        * (1 - impact_cia[metrics["I"]])
        * (1 - impact_cia[metrics["A"]])
    )
    if scope_changed:
        impact = 7.52 * (isc_base - 0.029) - 3.25 * (isc_base - 0.02) ** 15
    else:
        impact = 6.42 * isc_base
    exploitability = 8.22 * av * ac * pr * ui
    if impact <= 0:
        return 0.0
    if scope_changed:
        base = min(1.08 * (impact + exploitability), 10.0)
    else:
        base = min(impact + exploitability, 10.0)
    return round(math.ceil(base * 10 - 1e-9) / 10, 1)


def _parse_v3_vector(vector: str) -> dict[str, str] | None:
    version = cvss_version_of(vector)
    if version not in {"3.0", "3.1"}:
        return None

    parsed: dict[str, str] = {}
    for part in vector.split("/")[1:]:
        key, separator, value = part.partition(":")
        if not separator or key in parsed:
            return None
        parsed[key] = value

    required = {"AV", "AC", "PR", "UI", "S", "C", "I", "A"}
    if required - parsed.keys():
        return None
    for key in _LEGAL_METRICS:
        if parsed[key] not in _LEGAL_METRICS[key]:
            return None

    legal_pr = ("N", "L", "H")
    if parsed["PR"] not in legal_pr:
        return None
    return parsed
