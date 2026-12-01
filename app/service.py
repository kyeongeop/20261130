"""批量分诊核心逻辑:预览、提交(逐案原子)、批次撤销."""

from __future__ import annotations

import json
import sqlite3

from .db import transaction
from .schemas import (
    BulkChanges,
    CaseFilter,
    CommitRequest,
    CommitResponse,
    Conflict,
    FieldChange,
    PreviewRequest,
    PreviewResponse,
    UndoResponse,
)

CHANGEABLE_FIELDS = ("assignee", "exception_status")


def _select_cases(conn: sqlite3.Connection, filt: CaseFilter) -> list[sqlite3.Row]:
    sql = "SELECT * FROM cases WHERE 1=1"
    params: list[object] = []
    if filt.product:
        sql += " AND product = ?"
        params.append(filt.product)
    if filt.package:
        sql += " AND package = ?"
        params.append(filt.package)
    if filt.severities:
        placeholders = ", ".join("?" for _ in filt.severities)
        sql += f" AND severity IN ({placeholders})"
        params.extend(filt.severities)
    sql += " ORDER BY id"
    return list(conn.execute(sql, params))


def _requested_changes(changes: BulkChanges) -> dict[str, str]:
    return {f: v for f, v in changes.model_dump().items() if v is not None}


def _plan_case(
    row: sqlite3.Row,
    requested: dict[str, str],
    only_unassigned: bool,
) -> tuple[list[FieldChange], Conflict | None]:
    """计算单个案件的字段变化或冲突."""
    if (
        only_unassigned
        and "assignee" in requested
        and row["assignee"] is not None
        and row["assignee"] != requested["assignee"]
    ):
        return [], Conflict(
            case_id=row["id"],
            reason=f"案件已分配给 {row['assignee']},仅允许分派未分配案件",
        )
    diffs = [
        FieldChange(case_id=row["id"], field=field, old=row[field], new=new_value)
        for field, new_value in requested.items()
        if row[field] != new_value
    ]
    return diffs, None


def build_preview(conn: sqlite3.Connection, req: PreviewRequest) -> PreviewResponse:
    """提交前预览:案件数、逐字段变化、冲突与版本快照."""
    requested = _requested_changes(req.changes)
    rows = _select_cases(conn, req.filter)
    changes: list[FieldChange] = []
    conflicts: list[Conflict] = []
    unchanged: list[str] = []
    versions: dict[str, int] = {}
    for row in rows:
        versions[row["id"]] = row["version"]
        diffs, conflict = _plan_case(row, requested, req.only_unassigned)
        if conflict is not None:
            conflicts.append(conflict)
        elif diffs:
            changes.extend(diffs)
        else:
            unchanged.append(row["id"])
    return PreviewResponse(
        matched_count=len(rows),
        change_count=len(changes),
        changes=changes,
        conflicts=conflicts,
        unchanged=unchanged,
        case_versions=versions,
    )


def commit_bulk_triage(conn: sqlite3.Connection, req: CommitRequest) -> CommitResponse:
    """提交批量分诊.

    每个案件用一条带版本条件的 UPDATE 原子写入全部字段,
    版本不匹配或冲突的案件整体跳过,绝不会出现同一案件
    只改了一半(例如新旧两个负责人并存)的中间状态.
    成功的案件记录到变更批次,供后续撤销.
    """
    requested = _requested_changes(req.changes)
    rows = _select_cases(conn, req.filter)
    applied: list[str] = []
    failed: list[dict[str, str]] = []
    items: list[tuple[str, str, str | None, str | None]] = []

    with transaction(conn):
        for row in rows:
            case_id = row["id"]
            expected = req.expected_versions.get(case_id)
            if expected is not None and expected != row["version"]:
                failed.append({"case_id": case_id, "reason": "案件在预览后被他人修改,版本不匹配"})
                continue
            diffs, conflict = _plan_case(row, requested, req.only_unassigned)
            if conflict is not None:
                failed.append({"case_id": case_id, "reason": conflict.reason})
                continue
            if not diffs:
                continue
            set_clause = ", ".join(f"{field} = ?" for field in requested)
            params: list[object] = [requested[field] for field in requested]
            params.extend([case_id, row["version"]])
            cur = conn.execute(
                f"UPDATE cases SET {set_clause}, version = version + 1 "
                "WHERE id = ? AND version = ?",
                params,
            )
            if cur.rowcount != 1:
                failed.append({"case_id": case_id, "reason": "并发修改导致更新失败"})
                continue
            applied.append(case_id)
            items.extend((case_id, d.field, d.old, d.new) for d in diffs)

        action = ",".join(sorted(requested))
        cur = conn.execute(
            "INSERT INTO batches (action, summary) VALUES (?, ?)",
            (action, json.dumps({"applied": len(applied), "failed": len(failed)})),
        )
        batch_id = int(cur.lastrowid)
        conn.executemany(
            "INSERT INTO batch_items (batch_id, case_id, field, old_value, new_value) "
            "VALUES (?, ?, ?, ?, ?)",
            [(batch_id, *item) for item in items],
        )

    return CommitResponse(
        batch_id=batch_id,
        applied=applied,
        failed=[dict(f) for f in failed],  # type: ignore[misc]
    )


def undo_batch(conn: sqlite3.Connection, batch_id: int) -> UndoResponse | None:
    """撤销变更批次:把每个字段恢复到变更前的值.

    仅当案件当前值仍等于批次写入的新值时才回滚该字段,
    否则标记冲突并跳过,避免覆盖他人的后续修改.
    """
    batch = conn.execute("SELECT * FROM batches WHERE id = ?", (batch_id,)).fetchone()
    if batch is None:
        return None
    items = list(
        conn.execute(
            "SELECT * FROM batch_items WHERE batch_id = ? AND status = 'applied' "
            "ORDER BY id",
            (batch_id,),
        )
    )
    restored: list[str] = []
    failed: list[dict[str, str]] = []

    with transaction(conn):
        for item in items:
            case_id = item["case_id"]
            field = item["field"]
            if field not in CHANGEABLE_FIELDS:
                failed.append({"case_id": case_id, "reason": f"未知字段 {field}"})
                continue
            cur = conn.execute(
                f"UPDATE cases SET {field} = ?, version = version + 1 "
                "WHERE id = ? AND "
                + (f"{field} IS NULL" if item["new_value"] is None else f"{field} = ?"),
                (item["old_value"], case_id)
                if item["new_value"] is None
                else (item["old_value"], case_id, item["new_value"]),
            )
            if cur.rowcount != 1:
                failed.append({"case_id": case_id, "reason": f"字段 {field} 已被后续修改,跳过"})
                continue
            conn.execute(
                "UPDATE batch_items SET status = 'undone' WHERE id = ?", (item["id"],)
            )
            if case_id not in restored:
                restored.append(case_id)

        remaining = conn.execute(
            "SELECT COUNT(*) AS n FROM batch_items WHERE batch_id = ? AND status = 'applied'",
            (batch_id,),
        ).fetchone()["n"]
        if remaining == 0:
            status = "undone"
        elif restored:
            status = "partially_undone"
        else:
            status = batch["status"]
        conn.execute("UPDATE batches SET status = ? WHERE id = ?", (status, batch_id))

    return UndoResponse(
        batch_id=batch_id,
        status=status,
        restored=restored,
        failed=[dict(f) for f in failed],  # type: ignore[misc]
    )


def list_batches(conn: sqlite3.Connection) -> list[dict]:
    rows = conn.execute("SELECT * FROM batches ORDER BY id DESC").fetchall()
    return [
        {
            "id": row["id"],
            "created_at": row["created_at"],
            "action": row["action"],
            "status": row["status"],
            "summary": json.loads(row["summary"]),
        }
        for row in rows
    ]


def get_batch(conn: sqlite3.Connection, batch_id: int) -> dict | None:
    batch = conn.execute("SELECT * FROM batches WHERE id = ?", (batch_id,)).fetchone()
    if batch is None:
        return None
    items = conn.execute(
        "SELECT case_id, field, old_value, new_value, status FROM batch_items "
        "WHERE batch_id = ? ORDER BY id",
        (batch_id,),
    ).fetchall()
    return {
        "id": batch["id"],
        "created_at": batch["created_at"],
        "action": batch["action"],
        "status": batch["status"],
        "items": [dict(item) for item in items],
    }

