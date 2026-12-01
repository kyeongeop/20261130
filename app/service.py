from __future__ import annotations

import difflib
import json
import sqlite3
from datetime import datetime, timezone
from typing import Any, Iterable

from app.database import Database
from app.errors import ConflictError, InvalidOperationError, NotFoundError
from app.schemas import (
    AliasCreate,
    AssignRequest,
    CaseCreate,
    CaseStatusRequest,
    CommentCreate,
    ConfirmSuggestionRequest,
    MergeRequest,
    RejectSuggestionRequest,
    SourceRecordCreate,
    SplitRequest,
    UndoMergeRequest,
)


def utcnow() -> str:
    return (
        datetime.now(timezone.utc)
        .isoformat(timespec="seconds")
        .replace("+00:00", "Z")
    )


def normalize_alias(value: str) -> str:
    return " ".join(value.strip().upper().split())


def _json(value: Any) -> str:
    return json.dumps(value, ensure_ascii=False, sort_keys=True)


def _loads(value: str | None, fallback: Any) -> Any:
    if not value:
        return fallback
    try:
        return json.loads(value)
    except (TypeError, ValueError):
        return fallback


class TriageService:
    def __init__(self, database: Database):
        self.database = database

    def _connect(self) -> sqlite3.Connection:
        return self.database.connect()

    def _get_case(self, connection: sqlite3.Connection, case_id: int) -> sqlite3.Row:
        row = connection.execute(
            "SELECT * FROM cases WHERE id = ?", (case_id,)
        ).fetchone()
        if row is None:
            raise NotFoundError(f"case {case_id} not found")
        return row

    def _root_id(self, connection: sqlite3.Connection, case_id: int) -> int:
        current = self._get_case(connection, case_id)
        seen: set[int] = set()
        while current["merged_into_id"] is not None:
            if current["id"] in seen:
                raise InvalidOperationError("case merge chain contains a cycle")
            seen.add(current["id"])
            current = self._get_case(connection, current["merged_into_id"])
        return int(current["id"])

    def _member_rows(
        self, connection: sqlite3.Connection, root_id: int
    ) -> list[sqlite3.Row]:
        rows = connection.execute(
            """
            SELECT * FROM cases
            WHERE id = ? OR merged_into_id = ?
            ORDER BY CASE WHEN id = ? THEN 0 ELSE 1 END, id
            """,
            (root_id, root_id, root_id),
        ).fetchall()
        return list(rows)

    def _member_ids(self, connection: sqlite3.Connection, root_id: int) -> list[int]:
        return [int(row["id"]) for row in self._member_rows(connection, root_id)]

    def _current_assignee(
        self, connection: sqlite3.Connection, case_id: int
    ) -> str | None:
        row = connection.execute(
            """
            SELECT assignee FROM case_assignments
            WHERE case_id = ? AND unassigned_at IS NULL
            ORDER BY id DESC LIMIT 1
            """,
            (case_id,),
        ).fetchone()
        return str(row["assignee"]) if row else None

    def _assign(
        self,
        connection: sqlite3.Connection,
        case_id: int,
        assignee: str,
        assigned_by: str,
        now: str,
    ) -> None:
        connection.execute(
            """
            UPDATE case_assignments SET unassigned_at = ?
            WHERE case_id = ? AND unassigned_at IS NULL
            """,
            (now, case_id),
        )
        connection.execute(
            """
            INSERT INTO case_assignments
                (case_id, assignee, assigned_by, assigned_at)
            VALUES (?, ?, ?, ?)
            """,
            (case_id, assignee.strip(), assigned_by.strip(), now),
        )

    def _event(
        self,
        connection: sqlite3.Connection,
        case_id: int,
        event_type: str,
        actor: str,
        details: dict[str, Any],
        now: str,
    ) -> None:
        connection.execute(
            """
            INSERT INTO case_events (case_id, event_type, actor, details, created_at)
            VALUES (?, ?, ?, ?, ?)
            """,
            (case_id, event_type, actor, _json(details), now),
        )

    def _aliases_for_cases(
        self, connection: sqlite3.Connection, case_ids: Iterable[int]
    ) -> list[dict[str, Any]]:
        ids = list(case_ids)
        if not ids:
            return []
        placeholders = ",".join("?" for _ in ids)
        rows = connection.execute(
            f"""
            SELECT ra.alias, ra.normalized_alias, sr.source, sr.external_id,
                   sr.case_id
            FROM record_aliases ra
            JOIN source_records sr ON sr.id = ra.record_id
            WHERE sr.case_id IN ({placeholders})
            ORDER BY ra.normalized_alias, sr.source, sr.external_id
            """,
            ids,
        ).fetchall()
        grouped: dict[str, dict[str, Any]] = {}
        for row in rows:
            item = grouped.setdefault(
                row["normalized_alias"],
                {
                    "alias": row["alias"],
                    "normalized_alias": row["normalized_alias"],
                    "sources": [],
                },
            )
            item["sources"].append(
                {
                    "source": row["source"],
                    "external_id": row["external_id"],
                    "case_id": row["case_id"],
                }
            )
        return list(grouped.values())

    def _insert_source_record(
        self,
        connection: sqlite3.Connection,
        case_id: int,
        payload: SourceRecordCreate,
        now: str,
    ) -> int:
        try:
            cursor = connection.execute(
                """
                INSERT INTO source_records
                    (case_id, source, external_id, title, description, url,
                     published_at, created_at)
                VALUES (?, ?, ?, ?, ?, ?, ?, ?)
                """,
                (
                    case_id,
                    payload.source.strip(),
                    payload.external_id.strip(),
                    payload.title.strip(),
                    payload.description.strip(),
                    payload.url.strip(),
                    payload.published_at,
                    now,
                ),
            )
        except sqlite3.IntegrityError as exc:
            raise ConflictError(
                f"source record {payload.source}/{payload.external_id} already exists"
            ) from exc

        record_id = int(cursor.lastrowid)
        seen: set[str] = set()
        for candidate in [payload.external_id, *payload.aliases]:
            normalized = normalize_alias(candidate)
            if not normalized or normalized in seen:
                continue
            seen.add(normalized)
            connection.execute(
                """
                INSERT INTO record_aliases
                    (record_id, alias, normalized_alias, created_at)
                VALUES (?, ?, ?, ?)
                """,
                (record_id, candidate.strip(), normalized, now),
            )
        for item in payload.evidence:
            connection.execute(
                """
                INSERT INTO evidence
                    (record_id, kind, label, url, excerpt, created_at)
                VALUES (?, ?, ?, ?, ?, ?)
                """,
                (
                    record_id,
                    item.kind.strip(),
                    item.label.strip(),
                    item.url.strip(),
                    item.excerpt.strip(),
                    now,
                ),
            )
        return record_id

    def _upsert_suggestion(
        self,
        connection: sqlite3.Connection,
        left_case_id: int,
        right_case_id: int,
        matched_aliases: Iterable[str],
        now: str,
    ) -> None:
        if left_case_id == right_case_id:
            return
        left, right = sorted((int(left_case_id), int(right_case_id)))
        aliases = sorted(set(matched_aliases))
        row = connection.execute(
            """
            SELECT * FROM merge_suggestions
            WHERE left_case_id = ? AND right_case_id = ? AND status = 'pending'
            ORDER BY id LIMIT 1
            """,
            (left, right),
        ).fetchone()
        if row is None:
            connection.execute(
                """
                INSERT INTO merge_suggestions
                    (left_case_id, right_case_id, matched_aliases, rationale,
                     status, created_at)
                VALUES (?, ?, ?, ?, 'pending', ?)
                """,
                (
                    left,
                    right,
                    _json(aliases),
                    "共享别名: " + ", ".join(aliases),
                    now,
                ),
            )
            return
        existing = set(_loads(row["matched_aliases"], []))
        union = sorted(existing | set(aliases))
        connection.execute(
            """
            UPDATE merge_suggestions
            SET matched_aliases = ?, rationale = ?
            WHERE id = ?
            """,
            (_json(union), "共享别名: " + ", ".join(union), row["id"]),
        )

    def _suggest_for_case(
        self, connection: sqlite3.Connection, case_id: int
    ) -> None:
        root_id = self._root_id(connection, case_id)
        member_ids = self._member_ids(connection, root_id)
        aliases = {
            item["normalized_alias"]
            for item in self._aliases_for_cases(connection, member_ids)
        }
        if not aliases or not member_ids:
            return
        placeholders = ",".join("?" for _ in aliases)
        rows = connection.execute(
            f"""
            SELECT ra.normalized_alias, sr.case_id
            FROM record_aliases ra
            JOIN source_records sr ON sr.id = ra.record_id
            WHERE ra.normalized_alias IN ({placeholders})
              AND sr.case_id NOT IN ({','.join('?' for _ in member_ids)})
            """,
            [*aliases, *member_ids],
        ).fetchall()
        matched_by_root: dict[int, set[str]] = {}
        for row in rows:
            other_root = self._root_id(connection, int(row["case_id"]))
            if other_root == root_id:
                continue
            matched_by_root.setdefault(other_root, set()).add(
                row["normalized_alias"]
            )
        now = utcnow()
        for other_root, matched in matched_by_root.items():
            self._upsert_suggestion(connection, root_id, other_root, matched, now)

    def _serialize_record(
        self,
        connection: sqlite3.Connection,
        record: sqlite3.Row,
        baseline_id: int,
    ) -> dict[str, Any]:
        aliases = [
            row["alias"]
            for row in connection.execute(
                """
                SELECT alias FROM record_aliases
                WHERE record_id = ? ORDER BY id
                """,
                (record["id"],),
            ).fetchall()
        ]
        evidence = [
            {
                "id": row["id"],
                "kind": row["kind"],
                "label": row["label"],
                "url": row["url"],
                "excerpt": row["excerpt"],
            }
            for row in connection.execute(
                "SELECT * FROM evidence WHERE record_id = ? ORDER BY id",
                (record["id"],),
            ).fetchall()
        ]
        return {
            "id": record["id"],
            "case_id": record["case_id"],
            "source": record["source"],
            "external_id": record["external_id"],
            "title": record["title"],
            "description": record["description"],
            "url": record["url"],
            "published_at": record["published_at"],
            "aliases": aliases,
            "evidence": evidence,
            "is_description_baseline": record["id"] == baseline_id,
        }

    def _description_comparison(
        self, records: list[dict[str, Any]]
    ) -> dict[str, Any]:
        if not records:
            return {"baseline_record_id": None, "items": []}
        baseline = records[0]
        items: list[dict[str, Any]] = []
        for record in records:
            before = baseline["description"].splitlines(keepends=True)
            after = record["description"].splitlines(keepends=True)
            diff = list(
                difflib.unified_diff(
                    before,
                    after,
                    fromfile=(
                        f"{baseline['source']}/{baseline['external_id']}"
                    ),
                    tofile=f"{record['source']}/{record['external_id']}",
                    lineterm="",
                )
            )
            similarity = difflib.SequenceMatcher(
                None,
                baseline["description"],
                record["description"],
            ).ratio()
            items.append(
                {
                    "record_id": record["id"],
                    "source": record["source"],
                    "external_id": record["external_id"],
                    "similarity": round(similarity, 3),
                    "diff": diff,
                    "evidence_count": len(record["evidence"]),
                }
            )
        return {
            "baseline_record_id": baseline["id"],
            "baseline": (
                f"{baseline['source']}/{baseline['external_id']}"
            ),
            "items": items,
        }

    def _case_summary(
        self, connection: sqlite3.Connection, row: sqlite3.Row
    ) -> dict[str, Any]:
        root_id = int(row["id"])
        members = self._member_rows(connection, root_id)
        member_ids = [int(member["id"]) for member in members]
        placeholders = ",".join("?" for _ in member_ids)
        record_count = connection.execute(
            f"SELECT COUNT(*) FROM source_records WHERE case_id IN ({placeholders})",
            member_ids,
        ).fetchone()[0]
        comment_count = connection.execute(
            f"SELECT COUNT(*) FROM comments WHERE case_id IN ({placeholders})",
            member_ids,
        ).fetchone()[0]
        aliases = self._aliases_for_cases(connection, member_ids)
        pending = connection.execute(
            f"""
            SELECT COUNT(*) FROM merge_suggestions
            WHERE status = 'pending'
              AND (left_case_id IN ({placeholders})
                   OR right_case_id IN ({placeholders}))
            """,
            [*member_ids, *member_ids],
        ).fetchone()[0]
        return {
            "id": root_id,
            "title": row["title"],
            "summary": row["summary"],
            "status": row["status"],
            "assignee": self._current_assignee(connection, root_id),
            "created_at": row["created_at"],
            "updated_at": row["updated_at"],
            "is_merged": len(members) > 1,
            "member_count": len(members),
            "source_count": record_count,
            "comment_count": comment_count,
            "pending_suggestion_count": pending,
            "aliases": aliases,
            "sources": sorted(
                {
                    f"{item['source']}/{item['external_id']}"
                    for alias in aliases
                    for item in alias["sources"]
                }
            ),
        }

    def _case_detail(
        self, connection: sqlite3.Connection, case_id: int
    ) -> dict[str, Any]:
        root_id = self._root_id(connection, case_id)
        root = self._get_case(connection, root_id)
        members = self._member_rows(connection, root_id)
        member_ids = [int(member["id"]) for member in members]
        member_placeholders = ",".join("?" for _ in member_ids)

        member_details = []
        for member in members:
            member_details.append(
                {
                    "id": member["id"],
                    "title": member["title"],
                    "summary": member["summary"],
                    "status": member["status"],
                    "assignee": self._current_assignee(
                        connection, int(member["id"])
                    ),
                    "merged_into_id": member["merged_into_id"],
                    "split_from_id": member["split_from_id"],
                    "created_at": member["created_at"],
                }
            )

        record_rows = connection.execute(
            f"""
            SELECT * FROM source_records
            WHERE case_id IN ({member_placeholders})
            ORDER BY case_id, id
            """,
            member_ids,
        ).fetchall()
        baseline_id = int(record_rows[0]["id"]) if record_rows else 0
        records = [
            self._serialize_record(connection, row, baseline_id)
            for row in record_rows
        ]

        comments = [
            {
                "id": row["id"],
                "case_id": row["case_id"],
                "origin_case_title": row["origin_case_title"],
                "author": row["author"],
                "body": row["body"],
                "created_at": row["created_at"],
            }
            for row in connection.execute(
                f"""
                SELECT c.*, mc.title AS origin_case_title
                FROM comments c
                JOIN cases mc ON mc.id = c.case_id
                WHERE c.case_id IN ({member_placeholders})
                ORDER BY c.created_at, c.id
                """,
                member_ids,
            ).fetchall()
        ]
        assignments = [
            {
                "id": row["id"],
                "case_id": row["case_id"],
                "assignee": row["assignee"],
                "assigned_by": row["assigned_by"],
                "assigned_at": row["assigned_at"],
                "unassigned_at": row["unassigned_at"],
                "is_current": row["unassigned_at"] is None,
            }
            for row in connection.execute(
                f"""
                SELECT * FROM case_assignments
                WHERE case_id IN ({member_placeholders})
                ORDER BY assigned_at, id
                """,
                member_ids,
            ).fetchall()
        ]
        merge_history = [
            {
                "id": row["id"],
                "primary_case_id": row["primary_case_id"],
                "merged_case_id": row["merged_case_id"],
                "confirmed_by": row["confirmed_by"],
                "note": row["note"],
                "matched_aliases": _loads(row["matched_aliases"], []),
                "created_at": row["created_at"],
                "reverted_at": row["reverted_at"],
                "is_active": row["reverted_at"] is None,
            }
            for row in connection.execute(
                f"""
                SELECT * FROM merges
                WHERE primary_case_id IN ({member_placeholders})
                   OR merged_case_id IN ({member_placeholders})
                ORDER BY id DESC
                """,
                [*member_ids, *member_ids],
            ).fetchall()
        ]
        events = [
            {
                "id": row["id"],
                "event_type": row["event_type"],
                "actor": row["actor"],
                "details": _loads(row["details"], {}),
                "created_at": row["created_at"],
            }
            for row in connection.execute(
                f"""
                SELECT * FROM case_events
                WHERE case_id IN ({member_placeholders})
                ORDER BY id DESC LIMIT 100
                """,
                member_ids,
            ).fetchall()
        ]
        detail = self._case_summary(connection, root)
        detail.update(
            {
                "members": member_details,
                "source_records": records,
                "description_comparison": self._description_comparison(records),
                "comments": comments,
                "assignments": assignments,
                "merge_history": merge_history,
                "events": events,
                "split_candidate_case_ids": [
                    int(member["id"]) for member in members[1:]
                ],
            }
        )
        return detail

    def get_case(self, case_id: int) -> dict[str, Any]:
        with self._connect() as connection:
            return self._case_detail(connection, case_id)

    def list_cases(self, include_merged: bool = False) -> list[dict[str, Any]]:
        with self._connect() as connection:
            where = "" if include_merged else "WHERE merged_into_id IS NULL"
            rows = connection.execute(
                f"SELECT * FROM cases {where} ORDER BY updated_at DESC, id DESC"
            ).fetchall()
            return [self._case_summary(connection, row) for row in rows]

    def create_case(self, payload: CaseCreate) -> dict[str, Any]:
        now = utcnow()
        with self._connect() as connection:
            cursor = connection.execute(
                """
                INSERT INTO cases
                    (title, summary, status, created_at, updated_at)
                VALUES (?, ?, ?, ?, ?)
                """,
                (payload.title.strip(), payload.summary.strip(), payload.status, now, now),
            )
            case_id = int(cursor.lastrowid)
            if payload.assignee:
                self._assign(
                    connection,
                    case_id,
                    payload.assignee,
                    "case-creator",
                    now,
                )
            record_id = self._insert_source_record(
                connection, case_id, payload.source_record, now
            )
            self._event(
                connection,
                case_id,
                "case_created",
                "case-creator",
                {
                    "source_record_id": record_id,
                    "source": payload.source_record.source,
                    "external_id": payload.source_record.external_id,
                },
                now,
            )
            self._suggest_for_case(connection, case_id)
            return self._case_detail(connection, case_id)

    def add_source_record(
        self, case_id: int, payload: SourceRecordCreate
    ) -> dict[str, Any]:
        now = utcnow()
        with self._connect() as connection:
            root_id = self._root_id(connection, case_id)
            record_id = self._insert_source_record(
                connection, root_id, payload, now
            )
            connection.execute(
                "UPDATE cases SET updated_at = ? WHERE id = ?",
                (now, root_id),
            )
            self._event(
                connection,
                root_id,
                "source_record_added",
                "triage-user",
                {
                    "source_record_id": record_id,
                    "source": payload.source,
                    "external_id": payload.external_id,
                },
                now,
            )
            self._suggest_for_case(connection, root_id)
            return self._case_detail(connection, root_id)

    def add_alias(
        self, case_id: int, record_id: int, payload: AliasCreate
    ) -> dict[str, Any]:
        aliases = normalize_alias(payload.alias)
        if not aliases:
            raise InvalidOperationError("alias must not be blank")
        now = utcnow()
        with self._connect() as connection:
            root_id = self._root_id(connection, case_id)
            member_ids = self._member_ids(connection, root_id)
            placeholders = ",".join("?" for _ in member_ids)
            record = connection.execute(
                f"""
                SELECT * FROM source_records
                WHERE id = ? AND case_id IN ({placeholders})
                """,
                [record_id, *member_ids],
            ).fetchone()
            if record is None:
                raise NotFoundError(
                    f"source record {record_id} not found in case {case_id}"
                )
            connection.execute(
                """
                INSERT OR IGNORE INTO record_aliases
                    (record_id, alias, normalized_alias, created_at)
                VALUES (?, ?, ?, ?)
                """,
                (record_id, payload.alias.strip(), aliases, now),
            )
            connection.execute(
                "UPDATE cases SET updated_at = ? WHERE id = ?",
                (now, root_id),
            )
            self._event(
                connection,
                root_id,
                "alias_added",
                "triage-user",
                {
                    "record_id": record_id,
                    "alias": payload.alias.strip(),
                },
                now,
            )
            self._suggest_for_case(connection, root_id)
            return self._case_detail(connection, root_id)

    def add_comment(self, case_id: int, payload: CommentCreate) -> dict[str, Any]:
        now = utcnow()
        with self._connect() as connection:
            root_id = self._root_id(connection, case_id)
            connection.execute(
                """
                INSERT INTO comments (case_id, author, body, created_at)
                VALUES (?, ?, ?, ?)
                """,
                (
                    root_id,
                    payload.author.strip(),
                    payload.body.strip(),
                    now,
                ),
            )
            connection.execute(
                "UPDATE cases SET updated_at = ? WHERE id = ?",
                (now, root_id),
            )
            self._event(
                connection,
                root_id,
                "comment_added",
                payload.author.strip(),
                {},
                now,
            )
            return self._case_detail(connection, root_id)

    def assign_case(
        self, case_id: int, payload: AssignRequest
    ) -> dict[str, Any]:
        now = utcnow()
        with self._connect() as connection:
            root_id = self._root_id(connection, case_id)
            self._assign(
                connection,
                root_id,
                payload.assignee,
                payload.assigned_by,
                now,
            )
            connection.execute(
                "UPDATE cases SET updated_at = ? WHERE id = ?",
                (now, root_id),
            )
            self._event(
                connection,
                root_id,
                "assignee_changed",
                payload.assigned_by.strip(),
                {"assignee": payload.assignee.strip()},
                now,
            )
            return self._case_detail(connection, root_id)

    def set_status(
        self, case_id: int, payload: CaseStatusRequest
    ) -> dict[str, Any]:
        now = utcnow()
        with self._connect() as connection:
            root_id = self._root_id(connection, case_id)
            connection.execute(
                """
                UPDATE cases SET status = ?, updated_at = ?
                WHERE id = ?
                """,
                (payload.status, now, root_id),
            )
            self._event(
                connection,
                root_id,
                "status_changed",
                "triage-user",
                {"status": payload.status},
                now,
            )
            return self._case_detail(connection, root_id)

    def _suggestion_summary(
        self,
        connection: sqlite3.Connection,
        row: sqlite3.Row,
    ) -> dict[str, Any]:
        left = self._get_case(connection, int(row["left_case_id"]))
        right = self._get_case(connection, int(row["right_case_id"]))
        return {
            "id": row["id"],
            "status": row["status"],
            "matched_aliases": _loads(row["matched_aliases"], []),
            "rationale": row["rationale"],
            "created_at": row["created_at"],
            "decided_at": row["decided_at"],
            "decided_by": row["decided_by"],
            "merge_id": row["merge_id"],
            "note": row["note"],
            "left_case": self._case_summary(connection, left),
            "right_case": self._case_summary(connection, right),
        }

    def list_suggestions(
        self, status: str | None = "pending"
    ) -> list[dict[str, Any]]:
        with self._connect() as connection:
            if status:
                rows = connection.execute(
                    """
                    SELECT * FROM merge_suggestions
                    WHERE status = ? ORDER BY id DESC
                    """,
                    (status,),
                ).fetchall()
            else:
                rows = connection.execute(
                    "SELECT * FROM merge_suggestions ORDER BY id DESC"
                ).fetchall()
            return [self._suggestion_summary(connection, row) for row in rows]

    def get_suggestion(self, suggestion_id: int) -> dict[str, Any]:
        with self._connect() as connection:
            row = connection.execute(
                "SELECT * FROM merge_suggestions WHERE id = ?",
                (suggestion_id,),
            ).fetchone()
            if row is None:
                raise NotFoundError(
                    f"merge suggestion {suggestion_id} not found"
                )
            summary = self._suggestion_summary(connection, row)
            summary["left_detail"] = self._case_detail(
                connection, int(row["left_case_id"])
            )
            summary["right_detail"] = self._case_detail(
                connection, int(row["right_case_id"])
            )
            summary["cross_source_comparison"] = self._suggestion_comparison(
                connection, row
            )
            return summary

    def _suggestion_comparison(
        self, connection: sqlite3.Connection, row: sqlite3.Row
    ) -> dict[str, Any]:
        aliases = set(_loads(row["matched_aliases"], []))
        if not aliases:
            return {"matched_aliases": [], "items": []}
        left_ids = self._member_ids(connection, int(row["left_case_id"]))
        right_ids = self._member_ids(connection, int(row["right_case_id"]))
        all_ids = [*left_ids, *right_ids]
        placeholders = ",".join("?" for _ in all_ids)
        alias_placeholders = ",".join("?" for _ in aliases)
        records = connection.execute(
            f"""
            SELECT DISTINCT sr.*, ra.normalized_alias
            FROM source_records sr
            JOIN record_aliases ra ON ra.record_id = sr.id
            WHERE sr.case_id IN ({placeholders})
              AND ra.normalized_alias IN ({alias_placeholders})
            ORDER BY sr.case_id, sr.id
            """,
            [*all_ids, *aliases],
        ).fetchall()
        items = []
        for alias in sorted(aliases):
            related = [record for record in records if record["normalized_alias"] == alias]
            items.append(
                {
                    "alias": alias,
                    "left_records": [
                        self._serialize_record(connection, record, 0)
                        for record in related
                        if record["case_id"] in left_ids
                    ],
                    "right_records": [
                        self._serialize_record(connection, record, 0)
                        for record in related
                        if record["case_id"] in right_ids
                    ],
                }
            )
        return {"matched_aliases": sorted(aliases), "items": items}

    def _group_alias_set(
        self, connection: sqlite3.Connection, root_id: int
    ) -> set[str]:
        member_ids = self._member_ids(connection, root_id)
        return {
            alias["normalized_alias"]
            for alias in self._aliases_for_cases(connection, member_ids)
        }

    def _merge_groups(
        self,
        connection: sqlite3.Connection,
        primary_case_id: int,
        merged_case_ids: Iterable[int],
        confirmed_by: str,
        note: str,
        now: str,
    ) -> list[int]:
        primary_root = self._root_id(connection, primary_case_id)
        merge_ids: list[int] = []
        seen: set[int] = set()
        for requested_id in merged_case_ids:
            secondary_root = self._root_id(connection, requested_id)
            if secondary_root == primary_root or secondary_root in seen:
                continue
            seen.add(secondary_root)
            secondary_members = self._member_ids(connection, secondary_root)
            matched_aliases = sorted(
                self._group_alias_set(connection, primary_root)
                & self._group_alias_set(connection, secondary_root)
            )
            for member_id in secondary_members:
                cursor = connection.execute(
                    """
                    INSERT INTO merges
                        (primary_case_id, merged_case_id, confirmed_by, note,
                         matched_aliases, created_at)
                    VALUES (?, ?, ?, ?, ?, ?)
                    """,
                    (
                        primary_root,
                        member_id,
                        confirmed_by.strip(),
                        note.strip(),
                        _json(matched_aliases),
                        now,
                    ),
                )
                merge_ids.append(int(cursor.lastrowid))
            placeholders = ",".join("?" for _ in secondary_members)
            connection.execute(
                f"""
                UPDATE cases
                SET merged_into_id = ?, updated_at = ?
                WHERE id IN ({placeholders})
                """,
                [primary_root, now, *secondary_members],
            )
            connection.execute(
                """
                UPDATE merge_suggestions
                SET status = 'superseded', decided_at = ?, decided_by = ?,
                    note = ?
                WHERE status = 'pending'
                  AND (
                    left_case_id IN (
                        SELECT id FROM cases WHERE id = ? OR merged_into_id = ?
                    )
                    OR right_case_id IN (
                        SELECT id FROM cases WHERE id = ? OR merged_into_id = ?
                    )
                  )
                """,
                (
                    now,
                    confirmed_by.strip(),
                    "合并后由规范案件重新传递别名",
                    secondary_root,
                    secondary_root,
                    secondary_root,
                    secondary_root,
                ),
            )
            connection.execute(
                "UPDATE cases SET updated_at = ? WHERE id = ?",
                (now, primary_root),
            )
            self._event(
                connection,
                primary_root,
                "case_merged",
                confirmed_by.strip(),
                {
                    "merged_case_id": secondary_root,
                    "merged_case_ids": secondary_members,
                    "matched_aliases": matched_aliases,
                    "note": note.strip(),
                },
                now,
            )
            self._event(
                connection,
                secondary_root,
                "case_merged_into",
                confirmed_by.strip(),
                {"primary_case_id": primary_root},
                now,
            )
        self._suggest_for_case(connection, primary_root)
        return merge_ids

    def merge_cases(self, payload: MergeRequest) -> dict[str, Any]:
        if not payload.confirm:
            raise InvalidOperationError(
                "merge requires explicit human confirmation (confirm=true)"
            )
        now = utcnow()
        with self._connect() as connection:
            primary_root = self._root_id(connection, payload.primary_case_id)
            distinct_roots = {
                self._root_id(connection, case_id)
                for case_id in payload.merged_case_ids
            } - {primary_root}
            if not distinct_roots:
                raise InvalidOperationError(
                    "at least one different case is required for merge"
                )
            self._merge_groups(
                connection,
                primary_root,
                payload.merged_case_ids,
                payload.confirmed_by,
                payload.note,
                now,
            )
            return self._case_detail(connection, primary_root)

    def confirm_suggestion(
        self, suggestion_id: int, payload: ConfirmSuggestionRequest
    ) -> dict[str, Any]:
        if not payload.confirm:
            raise InvalidOperationError(
                "merge requires explicit human confirmation (confirm=true)"
            )
        now = utcnow()
        with self._connect() as connection:
            row = connection.execute(
                "SELECT * FROM merge_suggestions WHERE id = ?",
                (suggestion_id,),
            ).fetchone()
            if row is None:
                raise NotFoundError(
                    f"merge suggestion {suggestion_id} not found"
                )
            if row["status"] != "pending":
                raise ConflictError(
                    f"merge suggestion {suggestion_id} is already {row['status']}"
                )
            left_root = self._root_id(connection, int(row["left_case_id"]))
            right_root = self._root_id(connection, int(row["right_case_id"]))
            if left_root == right_root:
                raise ConflictError("suggested cases already belong to one case")
            if payload.primary_case_id is None:
                primary_root = left_root
            else:
                requested = self._root_id(
                    connection, payload.primary_case_id
                )
                if requested not in {left_root, right_root}:
                    raise InvalidOperationError(
                        "primary_case_id must be one of the suggested cases"
                    )
                primary_root = requested
            secondary_root = (
                right_root if primary_root == left_root else left_root
            )
            merge_ids = self._merge_groups(
                connection,
                primary_root,
                [secondary_root],
                payload.confirmed_by,
                payload.note,
                now,
            )
            connection.execute(
                """
                UPDATE merge_suggestions
                SET status = 'confirmed', decided_at = ?, decided_by = ?,
                    note = ?, merge_id = ?
                WHERE id = ?
                """,
                (
                    now,
                    payload.confirmed_by.strip(),
                    payload.note.strip(),
                    merge_ids[0] if merge_ids else None,
                    suggestion_id,
                ),
            )
            return self._case_detail(connection, primary_root)

    def reject_suggestion(
        self, suggestion_id: int, payload: RejectSuggestionRequest
    ) -> dict[str, Any]:
        now = utcnow()
        with self._connect() as connection:
            row = connection.execute(
                "SELECT * FROM merge_suggestions WHERE id = ?",
                (suggestion_id,),
            ).fetchone()
            if row is None:
                raise NotFoundError(
                    f"merge suggestion {suggestion_id} not found"
                )
            if row["status"] != "pending":
                raise ConflictError(
                    f"merge suggestion {suggestion_id} is already {row['status']}"
                )
            connection.execute(
                """
                UPDATE merge_suggestions
                SET status = 'rejected', decided_at = ?, decided_by = ?,
                    note = ?
                WHERE id = ?
                """,
                (
                    now,
                    payload.decided_by.strip(),
                    payload.note.strip(),
                    suggestion_id,
                ),
            )
            updated = connection.execute(
                "SELECT * FROM merge_suggestions WHERE id = ?",
                (suggestion_id,),
            ).fetchone()
            return self._suggestion_summary(connection, updated)

    def _split_members(
        self,
        connection: sqlite3.Connection,
        root_id: int,
        case_ids: Iterable[int],
        confirmed_by: str,
        note: str,
        now: str,
    ) -> list[int]:
        root = self._get_case(connection, root_id)
        if root["merged_into_id"] is not None:
            raise ConflictError("case is not the current merge target")
        selected = set(int(case_id) for case_id in case_ids)
        if not selected:
            raise InvalidOperationError("at least one merged case is required")
        if root_id in selected:
            raise InvalidOperationError(
                "the primary case cannot be split from itself"
            )
        members = {
            int(row["id"])
            for row in connection.execute(
                "SELECT id FROM cases WHERE merged_into_id = ?", (root_id,)
            ).fetchall()
        }
        missing = selected - members
        if missing:
            raise InvalidOperationError(
                "cases are not directly merged into this case: "
                + ", ".join(str(item) for item in sorted(missing))
            )
        for case_id in sorted(selected):
            connection.execute(
                """
                UPDATE cases
                SET merged_into_id = NULL, split_from_id = ?, updated_at = ?
                WHERE id = ?
                """,
                (root_id, now, case_id),
            )
            connection.execute(
                """
                UPDATE merges SET reverted_at = ?
                WHERE primary_case_id = ? AND merged_case_id = ?
                  AND reverted_at IS NULL
                """,
                (now, root_id, case_id),
            )
            self._event(
                connection,
                case_id,
                "case_split_restored",
                confirmed_by.strip(),
                {"primary_case_id": root_id, "note": note.strip()},
                now,
            )
        connection.execute(
            "UPDATE cases SET updated_at = ? WHERE id = ?", (now, root_id)
        )
        self._event(
            connection,
            root_id,
            "cases_split",
            confirmed_by.strip(),
            {"case_ids": sorted(selected), "note": note.strip()},
            now,
        )
        self._suggest_for_case(connection, root_id)
        for case_id in sorted(selected):
            self._suggest_for_case(connection, case_id)
        return sorted(selected)

    def split_case(
        self, case_id: int, payload: SplitRequest
    ) -> dict[str, Any]:
        if not payload.confirm:
            raise InvalidOperationError(
                "split requires explicit human confirmation (confirm=true)"
            )
        now = utcnow()
        with self._connect() as connection:
            root_id = self._root_id(connection, case_id)
            restored_ids = self._split_members(
                connection,
                root_id,
                payload.case_ids,
                payload.confirmed_by,
                payload.note,
                now,
            )
            return {
                "remaining_case": self._case_detail(connection, root_id),
                "restored_cases": [
                    self._case_detail(connection, restored_id)
                    for restored_id in restored_ids
                ],
                "message": "已恢复所选案件的历史评论与负责人",
            }

    def undo_merge(
        self, merge_id: int, payload: UndoMergeRequest
    ) -> dict[str, Any]:
        if not payload.confirm:
            raise InvalidOperationError(
                "split requires explicit human confirmation (confirm=true)"
            )
        now = utcnow()
        with self._connect() as connection:
            row = connection.execute(
                "SELECT * FROM merges WHERE id = ?", (merge_id,)
            ).fetchone()
            if row is None:
                raise NotFoundError(f"merge {merge_id} not found")
            if row["reverted_at"] is not None:
                raise ConflictError(f"merge {merge_id} has already been reverted")
            primary_root = self._root_id(
                connection, int(row["primary_case_id"])
            )
            merged_case_id = int(row["merged_case_id"])
            merged = self._get_case(connection, merged_case_id)
            if merged["merged_into_id"] != primary_root:
                raise ConflictError(
                    "merged case is no longer attached to the primary case"
                )
            restored_ids = self._split_members(
                connection,
                primary_root,
                [merged_case_id],
                payload.confirmed_by,
                payload.note,
                now,
            )
            return {
                "remaining_case": self._case_detail(connection, primary_root),
                "restored_cases": [
                    self._case_detail(connection, restored_id)
                    for restored_id in restored_ids
                ],
                "message": "合并已撤销，案件历史已恢复",
            }
