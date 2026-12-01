from __future__ import annotations

import json
import sqlite3
from dataclasses import asdict
from datetime import datetime, timezone

from app.schemas import (
    CandidateOut,
    CaseOut,
    ManualOverrideOut,
    SuggestionOut,
)
from app.suggestions import (
    CaseContext,
    MaintenanceRecord,
    Person,
    RankedCandidate,
    Suggestion,
    suggest_assignee,
)


def utc_now() -> datetime:
    return datetime.now(timezone.utc)


def parse_datetime(value: str) -> datetime:
    parsed = datetime.fromisoformat(value.replace("Z", "+00:00"))
    if parsed.tzinfo is None:
        return parsed.replace(tzinfo=timezone.utc)
    return parsed.astimezone(timezone.utc)


def _load_people(connection: sqlite3.Connection) -> list[Person]:
    rows = connection.execute(
        "SELECT id, name, team, active FROM people ORDER BY id"
    ).fetchall()
    return [
        Person(
            id=row["id"],
            name=row["name"],
            team=row["team"],
            active=bool(row["active"]),
        )
        for row in rows
    ]


def _load_maintenance(connection: sqlite3.Connection) -> list[MaintenanceRecord]:
    rows = connection.execute(
        """
        SELECT person_id, repository, package, action, occurred_at
        FROM maintenance_records
        """
    ).fetchall()
    return [
        MaintenanceRecord(
            person_id=row["person_id"],
            repository=row["repository"],
            package=row["package"],
            action=row["action"],
            occurred_at=parse_datetime(row["occurred_at"]),
        )
        for row in rows
    ]


def _serialize_candidate(candidate: RankedCandidate) -> dict[str, object]:
    return asdict(candidate)


def _candidate_from_json(value: dict[str, object]) -> CandidateOut:
    return CandidateOut.model_validate(value)


def _store_suggestion(
    connection: sqlite3.Connection,
    case_id: str,
    suggestion: Suggestion,
    generated_at: datetime,
) -> None:
    primary = suggestion.primary
    connection.execute(
        """
        INSERT INTO assignee_suggestions (
            case_id, primary_assignee_id, primary_score,
            primary_reasons_json, alternatives_json, generated_at
        ) VALUES (?, ?, ?, ?, ?, ?)
        ON CONFLICT(case_id) DO UPDATE SET
            primary_assignee_id = excluded.primary_assignee_id,
            primary_score = excluded.primary_score,
            primary_reasons_json = excluded.primary_reasons_json,
            alternatives_json = excluded.alternatives_json,
            generated_at = excluded.generated_at
        """,
        (
            case_id,
            primary.assignee_id if primary else None,
            primary.score if primary else None,
            json.dumps(primary.reasons if primary else [], ensure_ascii=False),
            json.dumps(
                [_serialize_candidate(item) for item in suggestion.alternatives],
                ensure_ascii=False,
            ),
            generated_at.isoformat(),
        ),
    )


def compute_case_suggestion(
    connection: sqlite3.Connection,
    case_id: str,
    *,
    now: datetime | None = None,
) -> tuple[Suggestion, datetime]:
    row = connection.execute(
        "SELECT id, package, repository, owning_team FROM cases WHERE id = ?",
        (case_id,),
    ).fetchone()
    if row is None:
        raise LookupError(f"案件不存在: {case_id}")

    generated_at = (now or utc_now()).astimezone(timezone.utc)
    suggestion = suggest_assignee(
        CaseContext(
            id=row["id"],
            package=row["package"],
            repository=row["repository"],
            owning_team=row["owning_team"],
        ),
        _load_people(connection),
        _load_maintenance(connection),
        now=generated_at,
    )
    _store_suggestion(connection, case_id, suggestion, generated_at)
    return suggestion, generated_at


def refresh_suggestions(
    connection: sqlite3.Connection,
    case_ids: list[str],
    *,
    now: datetime | None = None,
) -> None:
    generated_at = now or utc_now()
    for case_id in case_ids:
        compute_case_suggestion(connection, case_id, now=generated_at)


def _manual_override(
    connection: sqlite3.Connection,
    case_id: str,
) -> ManualOverrideOut | None:
    row = connection.execute(
        """
        SELECT o.assignee_id, p.name AS assignee_name, o.reason,
               o.overridden_by, o.updated_at
        FROM assignment_overrides AS o
        JOIN people AS p ON p.id = o.assignee_id
        WHERE o.case_id = ?
        """,
        (case_id,),
    ).fetchone()
    if row is None:
        return None
    return ManualOverrideOut(
        assignee_id=row["assignee_id"],
        assignee_name=row["assignee_name"],
        reason=row["reason"],
        overridden_by=row["overridden_by"],
        updated_at=parse_datetime(row["updated_at"]),
    )


def _cached_candidates(
    connection: sqlite3.Connection,
    case_id: str,
) -> tuple[CandidateOut | None, list[CandidateOut], datetime | None]:
    row = connection.execute(
        """
        SELECT s.primary_assignee_id, s.primary_score,
               s.primary_reasons_json, s.alternatives_json, s.generated_at,
               p.name AS primary_name, p.team AS primary_team
        FROM assignee_suggestions AS s
        LEFT JOIN people AS p ON p.id = s.primary_assignee_id
        WHERE s.case_id = ?
        """,
        (case_id,),
    ).fetchone()
    if row is None:
        return None, [], None

    primary = None
    if row["primary_assignee_id"] is not None and row["primary_name"] is not None:
        primary = CandidateOut(
            assignee_id=row["primary_assignee_id"],
            assignee_name=row["primary_name"],
            team=row["primary_team"],
            score=round(float(row["primary_score"] or 0.0), 2),
            reasons=json.loads(row["primary_reasons_json"]),
        )
    alternatives = [
        _candidate_from_json(item)
        for item in json.loads(row["alternatives_json"] or "[]")
    ]
    return primary, alternatives, parse_datetime(row["generated_at"])


def _ensure_suggestion(
    connection: sqlite3.Connection,
    case_id: str,
) -> tuple[CandidateOut | None, list[CandidateOut], datetime]:
    primary, alternatives, generated_at = _cached_candidates(connection, case_id)
    if generated_at is not None:
        return primary, alternatives, generated_at
    suggestion, generated_at = compute_case_suggestion(connection, case_id)
    return (
        CandidateOut.model_validate(_serialize_candidate(suggestion.primary))
        if suggestion.primary
        else None,
        [CandidateOut.model_validate(_serialize_candidate(c)) for c in suggestion.alternatives],
        generated_at,
    )


def get_case(connection: sqlite3.Connection, case_id: str) -> CaseOut:
    row = connection.execute(
        """
        SELECT id, title, package, repository, owning_team, status,
               imported_assignee_id
        FROM cases
        WHERE id = ?
        """,
        (case_id,),
    ).fetchone()
    if row is None:
        raise LookupError(f"案件不存在: {case_id}")

    primary, _, _ = _ensure_suggestion(connection, case_id)
    override = _manual_override(connection, case_id)
    imported_id = row["imported_assignee_id"]
    imported_name = None
    if imported_id:
        person = connection.execute(
            "SELECT name FROM people WHERE id = ?", (imported_id,)
        ).fetchone()
        imported_name = person["name"] if person else None

    if override:
        assignee_id = override.assignee_id
        assignee_name = override.assignee_name
        source = "manual_override"
    elif primary:
        assignee_id = primary.assignee_id
        assignee_name = primary.assignee_name
        source = "automatic_suggestion"
    elif imported_id:
        assignee_id = imported_id
        assignee_name = imported_name
        source = "imported"
    else:
        assignee_id = None
        assignee_name = None
        source = "unassigned"

    return CaseOut(
        id=row["id"],
        title=row["title"],
        package=row["package"],
        repository=row["repository"],
        owning_team=row["owning_team"],
        status=row["status"],
        assignee_id=assignee_id,
        assignee_name=assignee_name,
        assignment_source=source,
        imported_assignee_id=imported_id,
        suggested_assignee_id=primary.assignee_id if primary else None,
        suggested_assignee_name=primary.assignee_name if primary else None,
        manual_override=override,
    )


def list_cases(connection: sqlite3.Connection) -> list[CaseOut]:
    rows = connection.execute(
        "SELECT id FROM cases ORDER BY created_at, id"
    ).fetchall()
    return [get_case(connection, row["id"]) for row in rows]


def get_suggestion(connection: sqlite3.Connection, case_id: str) -> SuggestionOut:
    suggestion, generated_at = compute_case_suggestion(connection, case_id)
    connection.commit()
    case = get_case(connection, case_id)
    override = case.manual_override
    primary = suggestion.primary
    return SuggestionOut(
        case_id=case_id,
        suggested_assignee=(
            CandidateOut.model_validate(_serialize_candidate(primary))
            if primary
            else None
        ),
        alternatives=[
            CandidateOut.model_validate(_serialize_candidate(item))
            for item in suggestion.alternatives
        ],
        manual_override=override,
        effective_assignee_id=case.assignee_id,
        assignment_source=case.assignment_source,
        generated_at=generated_at,
        assignee_id=primary.assignee_id if primary else None,
        assignee_name=primary.assignee_name if primary else None,
        reasons=primary.reasons if primary else [],
    )


def set_manual_override(
    connection: sqlite3.Connection,
    case_id: str,
    assignee_id: str,
    *,
    reason: str | None = None,
    overridden_by: str | None = "human",
    now: datetime | None = None,
) -> CaseOut:
    if connection.execute("SELECT 1 FROM cases WHERE id = ?", (case_id,)).fetchone() is None:
        raise LookupError(f"案件不存在: {case_id}")
    person = connection.execute(
        "SELECT id FROM people WHERE id = ? AND active = 1", (assignee_id,)
    ).fetchone()
    if person is None:
        raise ValueError(f"负责人不存在或已停用: {assignee_id}")

    timestamp = (now or utc_now()).astimezone(timezone.utc).isoformat()
    existing = connection.execute(
        "SELECT created_at FROM assignment_overrides WHERE case_id = ?", (case_id,)
    ).fetchone()
    created_at = existing["created_at"] if existing else timestamp
    connection.execute(
        """
        INSERT INTO assignment_overrides (
            case_id, assignee_id, reason, overridden_by, created_at, updated_at
        ) VALUES (?, ?, ?, ?, ?, ?)
        ON CONFLICT(case_id) DO UPDATE SET
            assignee_id = excluded.assignee_id,
            reason = excluded.reason,
            overridden_by = excluded.overridden_by,
            updated_at = excluded.updated_at
        """,
        (case_id, assignee_id, reason, overridden_by, created_at, timestamp),
    )
    connection.commit()
    return get_case(connection, case_id)


def clear_manual_override(
    connection: sqlite3.Connection,
    case_id: str,
) -> CaseOut:
    if connection.execute("SELECT 1 FROM cases WHERE id = ?", (case_id,)).fetchone() is None:
        raise LookupError(f"案件不存在: {case_id}")
    connection.execute("DELETE FROM assignment_overrides WHERE case_id = ?", (case_id,))
    connection.commit()
    return get_case(connection, case_id)

