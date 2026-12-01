"""sqlite3.Row 到响应模型的转换。"""

from __future__ import annotations

import sqlite3

from app.policy.enums import DataLevel, ExceptionRequirement, Exposure, Reachability
from app.policy.models import CaseOut, ExceptionOut, RuleCondition, RuleOut
from app.policy.timeutil import parse_iso


def rule_out(row: sqlite3.Row) -> RuleOut:
    return RuleOut(
        id=row["id"],
        name=row["name"],
        description=row["description"],
        priority=row["priority"],
        deadline_days=row["deadline_days"],
        condition=RuleCondition(
            reachability=Reachability(row["reachability"]) if row["reachability"] else None,
            exposure=Exposure(row["exposure"]) if row["exposure"] else None,
            min_data_level=DataLevel(row["min_data_level"]) if row["min_data_level"] else None,
            exception_required=ExceptionRequirement(row["exception_required"]),
        ),
        enabled=bool(row["enabled"]),
        version=row["version"],
        created_at=parse_iso(row["created_at"]),
        updated_at=parse_iso(row["updated_at"]),
    )


def case_out(row: sqlite3.Row) -> CaseOut:
    raw_ids = row["applied_exception_ids"] or ""
    exception_ids = [int(part) for part in raw_ids.split(",") if part]
    return CaseOut(
        id=row["id"],
        title=row["title"],
        reachability=Reachability(row["reachability"]),
        exposure=Exposure(row["exposure"]),
        data_level=DataLevel(row["data_level"]),
        discovered_at=parse_iso(row["discovered_at"]),
        due_at=parse_iso(row["due_at"]),
        matched_rule_id=row["matched_rule_id"],
        matched_rule_name=row["matched_rule_name"],
        matched_rule_version=row["matched_rule_version"],
        deadline_days=row["deadline_days"],
        extension_days=row["extension_days"],
        applied_exception_ids=exception_ids,
        fallback_used=bool(row["fallback_used"]),
        recalculated_at=parse_iso(row["recalculated_at"]),
    )


def exception_out(row: sqlite3.Row) -> ExceptionOut:
    return ExceptionOut(
        id=row["id"],
        case_id=row["case_id"],
        reason=row["reason"],
        extension_days=row["extension_days"],
        expires_at=parse_iso(row["expires_at"]) if row["expires_at"] else None,
        created_at=parse_iso(row["created_at"]),
    )
