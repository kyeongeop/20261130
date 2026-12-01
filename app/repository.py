from __future__ import annotations

import json
import sqlite3
from typing import Any, Iterable

from app.db import utc_now
from app.domain import MAPPED_FIELDS, local_snapshot, remote_snapshot


class NotFoundError(Exception):
    pass


class RevisionConflictError(Exception):
    pass


def _loads(value: str | None) -> dict[str, str | None]:
    return json.loads(value) if value else {}


def get_case(connection: sqlite3.Connection, case_id: str) -> sqlite3.Row:
    row = connection.execute("SELECT * FROM cases WHERE id = ?", (case_id,)).fetchone()
    if row is None:
        raise NotFoundError(f"漏洞案件不存在: {case_id}")
    return row


def get_case_by_no(connection: sqlite3.Connection, case_no: str) -> sqlite3.Row | None:
    return connection.execute("SELECT * FROM cases WHERE case_no = ?", (case_no,)).fetchone()


def list_cases(connection: sqlite3.Connection) -> list[sqlite3.Row]:
    return list(connection.execute("SELECT * FROM cases ORDER BY case_no"))


def get_link(connection: sqlite3.Connection, case_id: str) -> sqlite3.Row | None:
    return connection.execute(
        "SELECT * FROM ticket_links WHERE case_id = ?", (case_id,)
    ).fetchone()


def get_remote_ticket(connection: sqlite3.Connection, ticket_id: str) -> sqlite3.Row:
    row = connection.execute(
        "SELECT * FROM remote_tickets WHERE ticket_id = ?", (ticket_id,)
    ).fetchone()
    if row is None:
        raise NotFoundError(f"工单不存在: {ticket_id}")
    return row


def get_remote_ticket_by_case_no(
    connection: sqlite3.Connection, case_no: str
) -> sqlite3.Row | None:
    return connection.execute(
        "SELECT * FROM remote_tickets WHERE case_no = ?", (case_no,)
    ).fetchone()


def list_remote_tickets(connection: sqlite3.Connection) -> list[sqlite3.Row]:
    return list(connection.execute("SELECT * FROM remote_tickets ORDER BY ticket_id"))


def create_remote_ticket(
    connection: sqlite3.Connection,
    ticket_id: str,
    case_no: str,
    title: str,
    snapshot: dict[str, str | None],
) -> sqlite3.Row:
    connection.execute(
        """
        INSERT INTO remote_tickets (
            ticket_id, case_no, title, owner, deadline, status,
            evidence_number, revision, updated_at
        ) VALUES (?, ?, ?, ?, ?, ?, ?, 1, ?)
        """,
        (
            ticket_id,
            case_no,
            title,
            snapshot["assignee"],
            snapshot["due_date"],
            snapshot["status"],
            snapshot["evidence_id"],
            utc_now(),
        ),
    )
    return get_remote_ticket(connection, ticket_id)


def update_remote_ticket(
    connection: sqlite3.Connection,
    ticket_id: str,
    snapshot_updates: dict[str, str | None],
    actor: str,
    expected_revision: int | None = None,
) -> tuple[sqlite3.Row, set[str]]:
    ticket = get_remote_ticket(connection, ticket_id)
    if expected_revision is not None and ticket["revision"] != expected_revision:
        raise RevisionConflictError(
            f"工单 {ticket_id} 版本已从 {expected_revision} 变为 {ticket['revision']}"
        )
    current = remote_snapshot(ticket)
    changed = {
        field
        for field, value in snapshot_updates.items()
        if field in MAPPED_FIELDS and current[field] != value
    }
    if not changed:
        return ticket, set()
    merged = {**current, **snapshot_updates}
    revision = ticket["revision"] + 1
    connection.execute(
        """
        UPDATE remote_tickets
        SET owner = ?, deadline = ?, status = ?, evidence_number = ?,
            revision = ?, updated_at = ?
        WHERE ticket_id = ?
        """,
        (
            merged["assignee"],
            merged["due_date"],
            merged["status"],
            merged["evidence_id"],
            revision,
            utc_now(),
            ticket_id,
        ),
    )
    connection.execute(
        """
        INSERT INTO remote_ticket_events (
            ticket_id, revision, changed_fields_json, actor, created_at
        ) VALUES (?, ?, ?, ?, ?)
        """,
        (
            ticket_id,
            revision,
            json.dumps(sorted(changed), ensure_ascii=False),
            actor,
            utc_now(),
        ),
    )
    return get_remote_ticket(connection, ticket_id), changed


def update_local_case(
    connection: sqlite3.Connection,
    case_id: str,
    snapshot_updates: dict[str, str | None],
) -> tuple[sqlite3.Row, set[str]]:
    case = get_case(connection, case_id)
    current = local_snapshot(case)
    changed = {
        field
        for field, value in snapshot_updates.items()
        if field in MAPPED_FIELDS and current[field] != value
    }
    if not changed:
        return case, set()
    merged = {**current, **snapshot_updates}
    connection.execute(
        """
        UPDATE cases
        SET assignee = ?, due_date = ?, status = ?, evidence_id = ?,
            local_revision = local_revision + 1, updated_at = ?
        WHERE id = ?
        """,
        (
            merged["assignee"],
            merged["due_date"],
            merged["status"],
            merged["evidence_id"],
            utc_now(),
            case_id,
        ),
    )
    return get_case(connection, case_id), changed


def upsert_link(
    connection: sqlite3.Connection,
    case_id: str,
    ticket_id: str,
    baseline: dict[str, str | None],
    remote_revision: int,
) -> sqlite3.Row:
    connection.execute(
        """
        INSERT INTO ticket_links (
            case_id, ticket_id, baseline_json, remote_revision, last_synced_at
        ) VALUES (?, ?, ?, ?, ?)
        ON CONFLICT(case_id) DO UPDATE SET
            ticket_id = excluded.ticket_id,
            baseline_json = excluded.baseline_json,
            remote_revision = excluded.remote_revision,
            last_synced_at = excluded.last_synced_at
        """,
        (
            case_id,
            ticket_id,
            json.dumps(baseline, ensure_ascii=False),
            remote_revision,
            utc_now(),
        ),
    )
    return get_link(connection, case_id)  # type: ignore[return-value]


def record_event(
    connection: sqlite3.Connection,
    case_id: str | None,
    ticket_id: str | None,
    direction: str,
    action: str,
    detail: dict[str, Any] | None = None,
) -> None:
    connection.execute(
        """
        INSERT INTO sync_events (
            case_id, ticket_id, direction, action, detail_json, created_at
        ) VALUES (?, ?, ?, ?, ?, ?)
        """,
        (
            case_id,
            ticket_id,
            direction,
            action,
            json.dumps(detail or {}, ensure_ascii=False),
            utc_now(),
        ),
    )


def create_conflict(
    connection: sqlite3.Connection,
    case_id: str,
    ticket_id: str,
    local: dict[str, str | None],
    remote: dict[str, str | None],
    baseline: dict[str, str | None],
    fields: Iterable[str],
) -> tuple[sqlite3.Row, bool]:
    existing = connection.execute(
        "SELECT * FROM conflicts WHERE ticket_id = ? AND status = 'open'",
        (ticket_id,),
    ).fetchone()
    if existing is not None:
        return existing, False
    cursor = connection.execute(
        """
        INSERT INTO conflicts (
            case_id, ticket_id, local_snapshot_json, remote_snapshot_json,
            baseline_snapshot_json, conflicting_fields_json, status, created_at
        ) VALUES (?, ?, ?, ?, ?, ?, 'open', ?)
        """,
        (
            case_id,
            ticket_id,
            json.dumps(local, ensure_ascii=False),
            json.dumps(remote, ensure_ascii=False),
            json.dumps(baseline, ensure_ascii=False),
            json.dumps(sorted(fields), ensure_ascii=False),
            utc_now(),
        ),
    )
    row = connection.execute(
        "SELECT * FROM conflicts WHERE id = ?", (cursor.lastrowid,)
    ).fetchone()
    return row, True


def get_conflict(connection: sqlite3.Connection, conflict_id: int) -> sqlite3.Row:
    row = connection.execute(
        "SELECT * FROM conflicts WHERE id = ?", (conflict_id,)
    ).fetchone()
    if row is None:
        raise NotFoundError(f"冲突不存在: {conflict_id}")
    return row


def list_conflicts(
    connection: sqlite3.Connection,
    status: str | None = "open",
) -> list[sqlite3.Row]:
    if status:
        return list(
            connection.execute(
                "SELECT * FROM conflicts WHERE status = ? ORDER BY id DESC", (status,)
            )
        )
    return list(connection.execute("SELECT * FROM conflicts ORDER BY id DESC"))


def resolve_conflict(
    connection: sqlite3.Connection,
    conflict_id: int,
    resolution: dict[str, str | None],
) -> sqlite3.Row:
    row = get_conflict(connection, conflict_id)
    if row["status"] != "open":
        raise RevisionConflictError("冲突已经处理，不能重复合并")
    connection.execute(
        """
        UPDATE conflicts
        SET status = 'resolved', resolution_json = ?, resolved_at = ?
        WHERE id = ?
        """,
        (json.dumps(resolution, ensure_ascii=False), utc_now(), conflict_id),
    )
    return get_conflict(connection, conflict_id)


def case_payload(connection: sqlite3.Connection, case: sqlite3.Row) -> dict[str, Any]:
    link = get_link(connection, case["id"])
    payload = dict(case)
    payload["ticket"] = None
    if link:
        payload["ticket"] = {
            "ticket_id": link["ticket_id"],
            "remote_revision": link["remote_revision"],
            "last_synced_at": link["last_synced_at"],
            "baseline": _loads(link["baseline_json"]),
        }
    return payload


def remote_payload(ticket: sqlite3.Row) -> dict[str, Any]:
    return dict(ticket)


def conflict_payload(row: sqlite3.Row) -> dict[str, Any]:
    return {
        "id": row["id"],
        "case_id": row["case_id"],
        "ticket_id": row["ticket_id"],
        "local_snapshot": _loads(row["local_snapshot_json"]),
        "remote_snapshot": _loads(row["remote_snapshot_json"]),
        "baseline_snapshot": _loads(row["baseline_snapshot_json"]),
        "conflicting_fields": _loads(row["conflicting_fields_json"]),
        "status": row["status"],
        "resolution": _loads(row["resolution_json"]),
        "created_at": row["created_at"],
        "resolved_at": row["resolved_at"],
    }
