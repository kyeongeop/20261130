"""数据库仓储：规则、案件、例外的读写与重算编排。"""

from __future__ import annotations

import sqlite3

from app.db import session
from app.policy.engine import DEFAULT_FALLBACK_DAYS, CaseFact, RuleFact, compute_due_at, select_rule
from app.policy.enums import DataLevel, ExceptionRequirement, Exposure, Reachability
from app.policy.models import CaseCreate, ExceptionCreate, RuleCreate, RuleUpdate
from app.policy.timeutil import parse_iso, to_iso, utcnow, utcnow_iso


class NotFoundError(LookupError):
    pass


class ConflictError(ValueError):
    pass


def _rule_row_to_fact(row: sqlite3.Row) -> RuleFact:
    return RuleFact(
        id=row["id"],
        name=row["name"],
        version=row["version"],
        priority=row["priority"],
        deadline_days=row["deadline_days"],
        reachability=Reachability(row["reachability"]) if row["reachability"] else None,
        exposure=Exposure(row["exposure"]) if row["exposure"] else None,
        min_data_level=DataLevel(row["min_data_level"]) if row["min_data_level"] else None,
        exception_required=ExceptionRequirement(row["exception_required"]),
    )


def get_policy_version(conn: sqlite3.Connection) -> int:
    row = conn.execute("SELECT value FROM policy_meta WHERE key = 'policy_version'").fetchone()
    return int(row["value"])


def _bump_policy_version(conn: sqlite3.Connection) -> int:
    conn.execute(
        "UPDATE policy_meta SET value = CAST(CAST(value AS INTEGER) + 1 AS TEXT) "
        "WHERE key = 'policy_version'"
    )
    return get_policy_version(conn)


def list_rules(conn: sqlite3.Connection, *, include_disabled: bool = True) -> list[sqlite3.Row]:
    sql = "SELECT * FROM deadline_rules"
    if not include_disabled:
        sql += " WHERE enabled = 1"
    sql += " ORDER BY priority, id"
    return list(conn.execute(sql))


def _active_rules(conn: sqlite3.Connection) -> list[RuleFact]:
    rows = conn.execute("SELECT * FROM deadline_rules WHERE enabled = 1 ORDER BY priority, id")
    return [_rule_row_to_fact(row) for row in rows]


def get_rule(conn: sqlite3.Connection, rule_id: int) -> sqlite3.Row:
    row = conn.execute("SELECT * FROM deadline_rules WHERE id = ?", (rule_id,)).fetchone()
    if row is None:
        raise NotFoundError(f"规则 {rule_id} 不存在")
    return row


def create_rule(conn: sqlite3.Connection, payload: RuleCreate) -> sqlite3.Row:
    now = utcnow_iso()
    with session(conn):
        cursor = conn.execute(
            """
            INSERT INTO deadline_rules
                (name, description, priority, deadline_days, reachability, exposure,
                 min_data_level, exception_required, enabled, version, created_at, updated_at)
            VALUES (?, ?, ?, ?, ?, ?, ?, ?, 1, 1, ?, ?)
            """,
            (
                payload.name,
                payload.description,
                payload.priority,
                payload.deadline_days,
                payload.condition.reachability.value if payload.condition.reachability else None,
                payload.condition.exposure.value if payload.condition.exposure else None,
                payload.condition.min_data_level.value
                if payload.condition.min_data_level
                else None,
                payload.condition.exception_required.value,
                now,
                now,
            ),
        )
        _bump_policy_version(conn)
        rule_id = cursor.lastrowid
    return get_rule(conn, rule_id)


def update_rule(conn: sqlite3.Connection, rule_id: int, payload: RuleUpdate) -> sqlite3.Row:
    existing = get_rule(conn, rule_id)
    condition = payload.condition
    fields: list[str] = []
    values: list[object] = []
    for column in ("name", "description", "priority", "deadline_days"):
        value = getattr(payload, column)
        if value is not None:
            fields.append(f"{column} = ?")
            values.append(value)
    if payload.enabled is not None:
        fields.append("enabled = ?")
        values.append(1 if payload.enabled else 0)
    if condition is not None:
        fields.extend(
            [
                "reachability = ?",
                "exposure = ?",
                "min_data_level = ?",
                "exception_required = ?",
            ]
        )
        values.extend(
            [
                condition.reachability.value if condition.reachability else None,
                condition.exposure.value if condition.exposure else None,
                condition.min_data_level.value if condition.min_data_level else None,
                condition.exception_required.value,
            ]
        )
    if not fields:
        return existing
    fields.append("updated_at = ?")
    values.append(utcnow_iso())
    fields.append("version = version + 1")
    with session(conn):
        conn.execute(
            f"UPDATE deadline_rules SET {', '.join(fields)} WHERE id = ?",
            (*values, rule_id),
        )
        _bump_policy_version(conn)
    return get_rule(conn, rule_id)


def delete_rule(conn: sqlite3.Connection, rule_id: int) -> None:
    get_rule(conn, rule_id)
    referenced = conn.execute(
        "SELECT COUNT(*) FROM cases WHERE matched_rule_id = ?", (rule_id,)
    ).fetchone()[0]
    if referenced:
        raise ConflictError(
            f"规则 {rule_id} 已被 {referenced} 个案件的快照引用，不能删除；"
            "可改为停用（enabled=false），停用只影响后续新案件与重算"
        )
    with session(conn):
        conn.execute("DELETE FROM deadline_rules WHERE id = ?", (rule_id,))
        _bump_policy_version(conn)


def active_exceptions_for_case(
    conn: sqlite3.Connection, case_id: int, *, now: str | None = None
) -> list[sqlite3.Row]:
    now = now or utcnow_iso()
    rows = conn.execute(
        "SELECT * FROM exceptions WHERE case_id = ? AND (expires_at IS NULL OR expires_at > ?) "
        "ORDER BY id",
        (case_id, now),
    )
    return list(rows)


def evaluate(
    conn: sqlite3.Connection,
    *,
    reachability: Reachability,
    exposure: Exposure,
    data_level: DataLevel,
    has_active_exception: bool,
) -> dict:
    fact = CaseFact(
        reachability=reachability,
        exposure=exposure,
        data_level=data_level,
        has_active_exception=has_active_exception,
    )
    match = select_rule(_active_rules(conn), fact)
    base_days = match.base_deadline_days
    return {
        "match": match,
        "base_deadline_days": base_days,
    }


def create_case(conn: sqlite3.Connection, payload: CaseCreate) -> sqlite3.Row:
    discovered = payload.discovered_at or utcnow()
    now_iso = utcnow_iso()
    with session(conn):
        cursor = conn.execute(
            """
            INSERT INTO cases
                (title, reachability, exposure, data_level, discovered_at, due_at,
                 matched_rule_id, matched_rule_name, matched_rule_version, deadline_days,
                 extension_days, applied_exception_ids, fallback_used, recalculated_at)
            VALUES (?, ?, ?, ?, ?, ?, NULL, NULL, NULL, 0, 0, '', 0, ?)
            """,
            (
                payload.title,
                payload.reachability.value,
                payload.exposure.value,
                payload.data_level.value,
                to_iso(discovered),
                to_iso(discovered),
                now_iso,
            ),
        )
        case_id = cursor.lastrowid
    recalculate_case(conn, case_id)
    return get_case(conn, case_id)


def get_case(conn: sqlite3.Connection, case_id: int) -> sqlite3.Row:
    row = conn.execute("SELECT * FROM cases WHERE id = ?", (case_id,)).fetchone()
    if row is None:
        raise NotFoundError(f"案件 {case_id} 不存在")
    return row


def list_cases(conn: sqlite3.Connection) -> list[sqlite3.Row]:
    return list(conn.execute("SELECT * FROM cases ORDER BY id"))


def add_exception(conn: sqlite3.Connection, payload: ExceptionCreate) -> sqlite3.Row:
    get_case(conn, payload.case_id)
    now = utcnow_iso()
    with session(conn):
        cursor = conn.execute(
            """
            INSERT INTO exceptions (case_id, reason, extension_days, expires_at, created_at)
            VALUES (?, ?, ?, ?, ?)
            """,
            (
                payload.case_id,
                payload.reason,
                payload.extension_days,
                to_iso(payload.expires_at) if payload.expires_at else None,
                now,
            ),
        )
        exception_id = cursor.lastrowid
    row = conn.execute("SELECT * FROM exceptions WHERE id = ?", (exception_id,)).fetchone()
    return row


def list_exceptions(conn: sqlite3.Connection, case_id: int) -> list[sqlite3.Row]:
    get_case(conn, case_id)
    return list(conn.execute("SELECT * FROM exceptions WHERE case_id = ? ORDER BY id", (case_id,)))


def recalculate_case(conn: sqlite3.Connection, case_id: int) -> tuple[sqlite3.Row, bool]:
    """按当前策略版本重算单个案件，返回（新行, 是否发生变化）。"""
    case = get_case(conn, case_id)
    before = _case_snapshot(case)
    now = utcnow()
    now_iso = now.isoformat()
    exceptions = active_exceptions_for_case(conn, case_id, now=now_iso)
    extension_days = sum(row["extension_days"] for row in exceptions)
    applied_ids = [row["id"] for row in exceptions]

    result = evaluate(
        conn,
        reachability=Reachability(case["reachability"]),
        exposure=Exposure(case["exposure"]),
        data_level=DataLevel(case["data_level"]),
        has_active_exception=bool(exceptions),
    )
    match = result["match"]
    rule = match.rule
    due_at = compute_due_at(
        parse_iso(case["discovered_at"]),
        result["base_deadline_days"],
        extension_days,
        now=now,
    )
    with session(conn):
        conn.execute(
            """
            UPDATE cases SET
                due_at = ?,
                matched_rule_id = ?,
                matched_rule_name = ?,
                matched_rule_version = ?,
                deadline_days = ?,
                extension_days = ?,
                applied_exception_ids = ?,
                fallback_used = ?,
                recalculated_at = ?
            WHERE id = ?
            """,
            (
                due_at.isoformat(),
                rule.id if rule else None,
                rule.name if rule else None,
                rule.version if rule else None,
                result["base_deadline_days"],
                extension_days,
                ",".join(str(ident) for ident in applied_ids),
                1 if match.fallback_used else 0,
                now_iso,
                case_id,
            ),
        )
    new_case = get_case(conn, case_id)
    return new_case, _case_snapshot(new_case) != before


def recalculate_all(conn: sqlite3.Connection) -> dict:
    """显式批量重算：只影响被调用时的全部现有案件。"""
    version_before = get_policy_version(conn)
    case_ids = [row["id"] for row in conn.execute("SELECT id FROM cases ORDER BY id")]
    changed = 0
    updated_rows: list[sqlite3.Row] = []
    for case_id in case_ids:
        row, did_change = recalculate_case(conn, case_id)
        updated_rows.append(row)
        changed += int(did_change)
    return {
        "recalculated": len(case_ids),
        "changed": changed,
        "policy_version_before": version_before,
        "policy_version_after": get_policy_version(conn),
        "rows": updated_rows,
    }


def _case_snapshot(row: sqlite3.Row) -> tuple:
    return (
        row["due_at"],
        row["matched_rule_id"],
        row["matched_rule_version"],
        row["deadline_days"],
        row["extension_days"],
        row["applied_exception_ids"],
        row["fallback_used"],
    )


def fallback_days() -> int:
    return DEFAULT_FALLBACK_DAYS
