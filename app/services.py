"""Application services for triage and evidence-based closure."""

from __future__ import annotations

import json
import sqlite3
from typing import Any

from app.domain import (
    clean_decision_note,
    clean_detail,
    clean_reference,
    closure_is_complete,
    group_evidence,
    missing_evidence_kinds,
    utc_now,
    validate_kind,
)


class WorkbenchError(Exception):
    """Base error translated to an HTTP response by the web layer."""

    status_code = 400


class NotFoundError(WorkbenchError):
    status_code = 404


class ValidationError(WorkbenchError):
    status_code = 422


class TransitionError(WorkbenchError):
    status_code = 409


def list_vulnerabilities(connection: sqlite3.Connection) -> list[sqlite3.Row]:
    return connection.execute(
        """
        SELECT
            v.*,
            COUNT(e.id) AS evidence_count,
            COUNT(DISTINCT e.kind) AS evidence_kind_count
        FROM vulnerabilities AS v
        LEFT JOIN remediation_evidence AS e ON e.vulnerability_id = v.id
        GROUP BY v.id
        ORDER BY
            CASE v.status
                WHEN 'pending_review' THEN 0
                WHEN 'open' THEN 1
                ELSE 2
            END,
            CASE v.severity
                WHEN 'critical' THEN 0
                WHEN 'high' THEN 1
                WHEN 'medium' THEN 2
                ELSE 3
            END,
            v.id
        """
    ).fetchall()


def get_vulnerability(connection: sqlite3.Connection, vulnerability_id: int) -> sqlite3.Row:
    row = connection.execute(
        "SELECT * FROM vulnerabilities WHERE id = ?", (vulnerability_id,)
    ).fetchone()
    if row is None:
        raise NotFoundError("漏洞不存在")
    return row


def list_evidence(
    connection: sqlite3.Connection, vulnerability_id: int
) -> list[sqlite3.Row]:
    return connection.execute(
        """
        SELECT * FROM remediation_evidence
        WHERE vulnerability_id = ?
        ORDER BY id
        """,
        (vulnerability_id,),
    ).fetchall()


def add_evidence(
    connection: sqlite3.Connection,
    vulnerability_id: int,
    *,
    kind: str,
    reference: str,
    detail: str,
) -> int:
    vulnerability = get_vulnerability(connection, vulnerability_id)
    if vulnerability["status"] == "closed":
        raise TransitionError("已关闭漏洞的证据已冻结，不能继续追加")
    try:
        kind = validate_kind(kind)
        reference = clean_reference(reference)
        detail = clean_detail(detail)
    except ValueError as exc:
        raise ValidationError(str(exc)) from exc

    now = utc_now()
    cursor = connection.execute(
        """
        INSERT INTO remediation_evidence
            (vulnerability_id, kind, reference, detail, created_at)
        VALUES (?, ?, ?, ?, ?)
        """,
        (vulnerability_id, kind, reference, detail, now),
    )
    connection.execute(
        "UPDATE vulnerabilities SET updated_at = ? WHERE id = ?",
        (now, vulnerability_id),
    )
    return int(cursor.lastrowid)


def attempt_closure(
    connection: sqlite3.Connection,
    vulnerability_id: int,
    *,
    note: str = "",
) -> dict[str, Any]:
    vulnerability = get_vulnerability(connection, vulnerability_id)
    if vulnerability["status"] == "closed":
        raise TransitionError("该漏洞已经关闭，不能重复提交")
    try:
        note = clean_decision_note(note)
    except ValueError as exc:
        raise ValidationError(str(exc)) from exc

    evidence = list_evidence(connection, vulnerability_id)
    missing = missing_evidence_kinds(evidence)
    complete = closure_is_complete(evidence)
    outcome = "closed" if complete else "pending_review"
    now = utc_now()

    connection.execute(
        """
        UPDATE vulnerabilities
        SET status = ?, updated_at = ?, closed_at = ?
        WHERE id = ?
        """,
        (outcome, now, now if complete else None, vulnerability_id),
    )
    connection.execute(
        """
        INSERT INTO closure_reviews
            (vulnerability_id, outcome, missing_kinds, note, created_at)
        VALUES (?, ?, ?, ?, ?)
        """,
        (
            vulnerability_id,
            outcome,
            json.dumps(list(missing), ensure_ascii=False),
            note,
            now,
        ),
    )
    return {
        "outcome": outcome,
        "missing": missing,
        "evidence_count": len(evidence),
    }


def get_reviews(
    connection: sqlite3.Connection, vulnerability_id: int
) -> list[dict[str, Any]]:
    rows = connection.execute(
        """
        SELECT * FROM closure_reviews
        WHERE vulnerability_id = ?
        ORDER BY id DESC
        """,
        (vulnerability_id,),
    ).fetchall()
    reviews: list[dict[str, Any]] = []
    for row in rows:
        review = dict(row)
        review["missing_kinds"] = json.loads(review["missing_kinds"])
        reviews.append(review)
    return reviews


def evidence_snapshot(evidence: list[sqlite3.Row]) -> dict[str, Any]:
    grouped = group_evidence(evidence)
    missing = missing_evidence_kinds(evidence)
    return {
        "grouped": grouped,
        "missing": missing,
        "complete": not missing,
        "counts": {kind: len(items) for kind, items in grouped.items()},
    }
