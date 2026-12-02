"""Convert source version constraints into OSV-style range events."""

from __future__ import annotations

import re

from app.models import NormalizedRange


_CLAUSE_RE = re.compile(
    r"(>=|<=|==|=|>|<)\s*([^,\s|;]+)|([^,\s|;]+)"
)
_ALL_VERSIONS = {"", "*", "all", "所有版本"}


def parse_constraints(
    raw_constraint: str | None,
    ecosystem: str,
    fixed_version: str | None = None,
) -> NormalizedRange:
    """Parse ``>=1.0,<2.0`` or ``1.2.3`` into normalized events."""
    text = (raw_constraint or "").strip()
    if text.casefold() in _ALL_VERSIONS:
        events = [{"introduced": "0"}]
        if fixed_version and fixed_version.strip():
            events.append({"fixed": fixed_version.strip()})
        return _range(ecosystem, events, raw_constraint)

    lower: str | None = None
    upper: tuple[str, str] | None = None
    exact_versions: list[str] = []

    for match in _CLAUSE_RE.finditer(text):
        operator = match.group(1) or ""
        version = (match.group(2) or match.group(3) or "").strip()
        if not version:
            continue
        if operator in {">=", ">"}:
            lower = version
        elif operator == "<":
            upper = ("fixed", version)
        elif operator == "<=":
            upper = ("last_affected", version)
        elif operator in {"==", "="}:
            exact_versions.append(version)
        else:
            exact_versions.append(version)

    if exact_versions:
        events: list[dict[str, str]] = []
        for version in exact_versions:
            events.append({"introduced": version})
            events.append(
                {"fixed": fixed_version.strip() if fixed_version else _next_patch(version)}
            )
        return _range(ecosystem, events, raw_constraint)

    if lower is None and upper is not None:
        lower = "0"
    events = []
    if lower is not None:
        events.append({"introduced": lower})
    if upper is not None:
        events.append({upper[0]: upper[1]})
    if not events:
        events = [{"introduced": "0"}]
    return _range(ecosystem, events, raw_constraint)


def _range(
    ecosystem: str, events: list[dict[str, str]], raw_constraint: str | None
) -> NormalizedRange:
    return NormalizedRange(
        ecosystem=ecosystem,
        events=events,
        raw_constraint=raw_constraint,
    )


def _next_patch(version: str) -> str:
    parts = version.split(".")
    try:
        parts[-1] = str(int(parts[-1]) + 1)
    except ValueError:
        return f"{version}-next"
    return ".".join(parts)
