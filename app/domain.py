"""Domain rules for vulnerability closure evidence."""

from __future__ import annotations

from collections.abc import Iterable, Mapping
from datetime import datetime, timezone

EVIDENCE_KINDS = ("commit", "regression_test", "release_version", "verifier")

EVIDENCE_LABELS = {
    "commit": "关联提交",
    "regression_test": "回归测试",
    "release_version": "发布版本",
    "verifier": "验证人",
}

EVIDENCE_HINTS = {
    "commit": "填写提交 SHA 或代码仓库提交链接",
    "regression_test": "填写测试用例路径、用例 ID 或 CI 测试报告链接",
    "release_version": "填写包含修复的版本号或发布记录链接",
    "verifier": "填写完成验证的人及其身份/联系方式",
}

STATUS_LABELS = {
    "open": "待修复",
    "pending_review": "待复核",
    "closed": "已关闭",
}

SEVERITY_LABELS = {
    "critical": "严重",
    "high": "高危",
    "medium": "中危",
    "low": "低危",
}


def utc_now() -> str:
    """Return a stable, sortable UTC timestamp."""
    return datetime.now(timezone.utc).replace(microsecond=0).isoformat()


def group_evidence(
    evidence: Iterable[Mapping[str, object]],
) -> dict[str, list[Mapping[str, object]]]:
    """Group evidence rows by kind while preserving their input order."""
    grouped: dict[str, list[Mapping[str, object]]] = {kind: [] for kind in EVIDENCE_KINDS}
    for item in evidence:
        kind = str(item["kind"])
        if kind in grouped:
            grouped[kind].append(item)
    return grouped


def missing_evidence_kinds(evidence: Iterable[Mapping[str, object]]) -> tuple[str, ...]:
    """Return required evidence categories that have no accepted entry."""
    present = {str(item["kind"]) for item in evidence}
    return tuple(kind for kind in EVIDENCE_KINDS if kind not in present)


def closure_is_complete(evidence: Iterable[Mapping[str, object]]) -> bool:
    """A closure packet is complete only when all four evidence types exist."""
    return not missing_evidence_kinds(evidence)


def clean_reference(value: str) -> str:
    """Validate and normalize a user-supplied evidence reference."""
    reference = value.strip()
    if not reference:
        raise ValueError("证据内容不能为空")
    if len(reference) > 500:
        raise ValueError("证据内容不能超过 500 个字符")
    return reference


def clean_detail(value: str) -> str:
    """Validate optional evidence context."""
    detail = value.strip()
    if len(detail) > 2000:
        raise ValueError("证据说明不能超过 2000 个字符")
    return detail


def clean_decision_note(value: str) -> str:
    """Validate the optional note attached to a closure attempt."""
    note = value.strip()
    if len(note) > 2000:
        raise ValueError("复核说明不能超过 2000 个字符")
    return note


def validate_kind(kind: str) -> str:
    """Reject evidence categories outside the closure contract."""
    if kind not in EVIDENCE_KINDS:
        raise ValueError("未知的修复证据类型")
    return kind
