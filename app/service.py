from __future__ import annotations

import json
import sqlite3
from collections.abc import Callable
from datetime import datetime, timedelta
from typing import Any
from uuid import uuid4

from app.config import Settings
from app.db import Database
from app.errors import DomainError
from app.schemas import (
    FalsePositiveExceptionCreate,
    FindingCreate,
    FindingUpdate,
)
from app.timeutils import from_iso, to_iso, utcnow

Clock = Callable[[], datetime]

CONDITION_FIELDS = ("reachable", "package_version", "deployment_scope")
CONDITION_REASONS = {
    "reachable": "reachability_changed",
    "package_version": "version_changed",
    "deployment_scope": "deployment_scope_changed",
}


class TriageService:
    def __init__(
        self,
        database: Database,
        settings: Settings,
        clock: Clock = utcnow,
    ) -> None:
        self.database = database
        self.settings = settings
        self.clock = clock

    def initialize(self) -> None:
        self.database.initialize()

    # ------------------------------------------------------------------
    # Findings
    # ------------------------------------------------------------------
    def create_finding(self, payload: FindingCreate) -> dict[str, Any]:
        now = self.clock()
        finding_id = payload.id or f"fnd_{uuid4().hex}"
        try:
            with self.database.connection() as conn:
                conn.execute(
                    """
                    INSERT INTO findings (
                        id, vulnerability_id, package_name, package_version,
                        reachable, deployment_scope, created_at, updated_at
                    ) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
                    """,
                    (
                        finding_id,
                        payload.vulnerability_id,
                        payload.package_name,
                        payload.package_version,
                        int(payload.reachable),
                        payload.deployment_scope,
                        to_iso(now),
                        to_iso(now),
                    ),
                )
                row = self._finding_row(conn, finding_id)
                return self._finding_out(conn, row, now)
        except sqlite3.IntegrityError as exc:
            raise DomainError(
                409,
                f"finding '{finding_id}' already exists",
                code="finding_exists",
            ) from exc

    def get_finding(self, finding_id: str) -> dict[str, Any]:
        now = self.clock()
        with self.database.connection() as conn:
            self._sweep_connection(conn, now)
            row = self._finding_row(conn, finding_id)
            return self._finding_out(conn, row, now)

    def list_findings(self) -> list[dict[str, Any]]:
        now = self.clock()
        with self.database.connection() as conn:
            self._sweep_connection(conn, now)
            rows = conn.execute(
                "SELECT * FROM findings ORDER BY created_at, id"
            ).fetchall()
            return [self._finding_out(conn, row, now) for row in rows]

    def update_finding(
        self, finding_id: str, payload: FindingUpdate
    ) -> dict[str, Any]:
        changes = {
            key: value
            for key, value in payload.model_dump(exclude_unset=True).items()
            if value is not None
        }
        now = self.clock()
        with self.database.connection() as conn:
            before = self._finding_row(conn, finding_id)
            condition_changes = {
                field: changes[field]
                for field in CONDITION_FIELDS
                if field in changes and changes[field] != before[field]
            }
            if condition_changes:
                active_rows = conn.execute(
                    """
                    SELECT * FROM false_positive_exceptions
                    WHERE finding_id = ? AND status IN ('pending', 'approved')
                    ORDER BY requested_at
                    """,
                    (finding_id,),
                ).fetchall()
                invalidated_ids: list[str] = []
                for exception_row in active_rows:
                    details = self._condition_changes_for_exception(
                        exception_row, before, changes
                    )
                    reasons = [CONDITION_REASONS[item["field"]] for item in details]
                    self._invalidate_exception(
                        conn,
                        exception_row,
                        reasons or ["conditions_changed"],
                        details,
                        now,
                        actor="system:condition_change",
                    )
                    invalidated_ids.append(exception_row["id"])
            else:
                invalidated_ids = []

            if changes:
                assignments = ", ".join(f"{field} = ?" for field in changes)
                conn.execute(
                    f"UPDATE findings SET {assignments}, updated_at = ? WHERE id = ?",
                    (*changes.values(), to_iso(now), finding_id),
                )

            row = self._finding_row(conn, finding_id)
            result = self._finding_out(conn, row, now)
            result["invalidated_exception_ids"] = invalidated_ids
            return result

    # ------------------------------------------------------------------
    # Package maintainers
    # ------------------------------------------------------------------
    def add_maintainer(self, package_name: str, maintainer_id: str) -> dict[str, Any]:
        now = self.clock()
        with self.database.connection() as conn:
            conn.execute(
                """
                INSERT OR IGNORE INTO package_maintainers
                    (package_name, maintainer_id, created_at)
                VALUES (?, ?, ?)
                """,
                (package_name, maintainer_id, to_iso(now)),
            )
            row = conn.execute(
                """
                SELECT * FROM package_maintainers
                WHERE package_name = ? AND maintainer_id = ?
                """,
                (package_name, maintainer_id),
            ).fetchone()
            return self._maintainer_out(row)

    def list_maintainers(self, package_name: str) -> list[dict[str, Any]]:
        with self.database.connection() as conn:
            rows = conn.execute(
                """
                SELECT * FROM package_maintainers
                WHERE package_name = ? ORDER BY maintainer_id
                """,
                (package_name,),
            ).fetchall()
            return [self._maintainer_out(row) for row in rows]

    # ------------------------------------------------------------------
    # False-positive exceptions
    # ------------------------------------------------------------------
    def create_exception(
        self, payload: FalsePositiveExceptionCreate
    ) -> dict[str, Any]:
        now = self.clock()
        expires_at = self._as_utc(payload.expires_at)
        if expires_at <= now:
            raise DomainError(
                422,
                "expires_at must be in the future",
                code="invalid_expiry",
            )
        exception_id = f"fpe_{uuid4().hex}"
        evidence = [item.model_dump() for item in payload.evidence]
        with self.database.connection() as conn:
            finding = self._finding_row(conn, payload.finding_id)
            try:
                conn.execute(
                    """
                    INSERT INTO false_positive_exceptions (
                        id, finding_id, status, justification, evidence_json,
                        condition_reachable, condition_package_version,
                        condition_deployment_scope, expires_at, requested_by,
                        requested_at, review_assignee, created_at, updated_at
                    ) VALUES (?, ?, 'pending', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
                    """,
                    (
                        exception_id,
                        finding["id"],
                        payload.justification,
                        json.dumps(evidence, ensure_ascii=False),
                        finding["reachable"],
                        finding["package_version"],
                        finding["deployment_scope"],
                        to_iso(expires_at),
                        payload.requested_by,
                        to_iso(now),
                        payload.review_assignee,
                        to_iso(now),
                        to_iso(now),
                    ),
                )
            except sqlite3.IntegrityError as exc:
                raise DomainError(
                    409,
                    "finding already has a pending or approved false-positive exception",
                    code="active_exception_exists",
                ) from exc
            self._record_event(
                conn,
                exception_id,
                "requested",
                payload.requested_by,
                {
                    "expires_at": to_iso(expires_at),
                    "conditions": {
                        "reachable": bool(finding["reachable"]),
                        "package_version": finding["package_version"],
                        "deployment_scope": finding["deployment_scope"],
                    },
                    "evidence_count": len(evidence),
                },
                now,
            )
            return self._exception_out(self._exception_row(conn, exception_id))

    def get_exception(self, exception_id: str) -> dict[str, Any]:
        with self.database.connection() as conn:
            self._sweep_connection(conn, self.clock())
            return self._exception_out(self._exception_row(conn, exception_id))

    def list_exceptions(
        self,
        *,
        status: str | None = None,
        finding_id: str | None = None,
        package_name: str | None = None,
    ) -> list[dict[str, Any]]:
        clauses: list[str] = []
        params: list[Any] = []
        if status is not None:
            clauses.append("e.status = ?")
            params.append(status)
        if finding_id is not None:
            clauses.append("e.finding_id = ?")
            params.append(finding_id)
        if package_name is not None:
            clauses.append("f.package_name = ?")
            params.append(package_name)
        where = f"WHERE {' AND '.join(clauses)}" if clauses else ""
        with self.database.connection() as conn:
            self._sweep_connection(conn, self.clock())
            rows = conn.execute(
                f"""
                SELECT e.* FROM false_positive_exceptions e
                JOIN findings f ON f.id = e.finding_id
                {where}
                ORDER BY e.requested_at DESC, e.id
                """,
                params,
            ).fetchall()
            return [self._exception_out(row) for row in rows]

    def approve_exception(
        self, exception_id: str, approved_by: str, note: str | None
    ) -> dict[str, Any]:
        now = self.clock()
        with self.database.connection() as conn:
            exception = self._exception_row(conn, exception_id)
            finding = self._finding_row(conn, exception["finding_id"])
            self._require_maintainer(conn, finding["package_name"], approved_by)
            if exception["status"] != "pending":
                raise DomainError(
                    409,
                    f"exception is {exception['status']}, expected pending",
                    code="invalid_state",
                )
            if from_iso(exception["expires_at"]) <= now:
                self._expire_exception(conn, exception, now)
                conn.commit()
                raise DomainError(
                    409,
                    "exception has expired",
                    code="exception_expired",
                )
            mismatches = self._snapshot_mismatches(exception, finding)
            if mismatches:
                reasons = [CONDITION_REASONS[item["field"]] for item in mismatches]
                self._invalidate_exception(
                    conn,
                    exception,
                    reasons or ["conditions_changed"],
                    mismatches,
                    now,
                    actor=approved_by,
                )
                conn.commit()
                raise DomainError(
                    409,
                    "finding conditions changed; the exception is no longer valid",
                    code="conditions_changed",
                    context={"changes": mismatches},
                )

            conn.execute(
                """
                UPDATE false_positive_exceptions
                SET status = 'approved', approved_by = ?, approved_at = ?,
                    decision_note = ?, updated_at = ?
                WHERE id = ?
                """,
                (approved_by, to_iso(now), note, to_iso(now), exception_id),
            )
            self._record_event(
                conn,
                exception_id,
                "approved",
                approved_by,
                {"note": note},
                now,
            )
            approved = self._exception_row(conn, exception_id)
            if from_iso(approved["expires_at"]) <= now + timedelta(
                days=self.settings.review_window_days
            ):
                self._ensure_review_task(conn, approved, "expiring_soon", now)
            return self._exception_out(approved)

    def reject_exception(
        self, exception_id: str, rejected_by: str, note: str
    ) -> dict[str, Any]:
        now = self.clock()
        with self.database.connection() as conn:
            exception = self._exception_row(conn, exception_id)
            finding = self._finding_row(conn, exception["finding_id"])
            self._require_maintainer(conn, finding["package_name"], rejected_by)
            if exception["status"] != "pending":
                raise DomainError(
                    409,
                    f"exception is {exception['status']}, expected pending",
                    code="invalid_state",
                )
            if from_iso(exception["expires_at"]) <= now:
                self._expire_exception(conn, exception, now)
                conn.commit()
                raise DomainError(
                    409,
                    "exception has expired",
                    code="exception_expired",
                )
            conn.execute(
                """
                UPDATE false_positive_exceptions
                SET status = 'rejected', rejected_by = ?, rejected_at = ?,
                    decision_note = ?, updated_at = ?
                WHERE id = ?
                """,
                (rejected_by, to_iso(now), note, to_iso(now), exception_id),
            )
            self._record_event(
                conn,
                exception_id,
                "rejected",
                rejected_by,
                {"note": note},
                now,
            )
            return self._exception_out(self._exception_row(conn, exception_id))

    def get_events(self, exception_id: str) -> list[dict[str, Any]]:
        with self.database.connection() as conn:
            self._exception_row(conn, exception_id)
            rows = conn.execute(
                """
                SELECT * FROM exception_events
                WHERE exception_id = ? ORDER BY id
                """,
                (exception_id,),
            ).fetchall()
            return [self._event_out(row) for row in rows]

    # ------------------------------------------------------------------
    # Expiry review tasks
    # ------------------------------------------------------------------
    def list_review_tasks(
        self,
        *,
        status: str | None = None,
        exception_id: str | None = None,
        due_before: datetime | None = None,
    ) -> list[dict[str, Any]]:
        clauses: list[str] = []
        params: list[Any] = []
        if status is not None:
            clauses.append("status = ?")
            params.append(status)
        if exception_id is not None:
            clauses.append("exception_id = ?")
            params.append(exception_id)
        if due_before is not None:
            clauses.append("due_at <= ?")
            params.append(to_iso(self._as_utc(due_before)))
        where = f"WHERE {' AND '.join(clauses)}" if clauses else ""
        with self.database.connection() as conn:
            self._sweep_connection(conn, self.clock())
            rows = conn.execute(
                f"""
                SELECT * FROM review_tasks {where}
                ORDER BY due_at, created_at, id
                """,
                params,
            ).fetchall()
            return [self._review_task_out(row) for row in rows]

    def complete_review_task(
        self, task_id: str, completed_by: str, note: str | None
    ) -> dict[str, Any]:
        now = self.clock()
        with self.database.connection() as conn:
            row = conn.execute(
                "SELECT * FROM review_tasks WHERE id = ?", (task_id,)
            ).fetchone()
            if row is None:
                raise DomainError(
                    404, f"review task '{task_id}' not found", code="not_found"
                )
            if row["status"] != "open":
                raise DomainError(
                    409,
                    f"review task is {row['status']}, expected open",
                    code="invalid_state",
                )
            conn.execute(
                """
                UPDATE review_tasks
                SET status = 'completed', completed_at = ?, completed_by = ?,
                    completion_note = ?
                WHERE id = ?
                """,
                (to_iso(now), completed_by, note, task_id),
            )
            self._record_event(
                conn,
                row["exception_id"],
                "review_task_completed",
                completed_by,
                {"task_id": task_id, "note": note},
                now,
            )
            completed = conn.execute(
                "SELECT * FROM review_tasks WHERE id = ?", (task_id,)
            ).fetchone()
            return self._review_task_out(completed)

    def sweep(self) -> dict[str, Any]:
        """Expire due exceptions and create tasks for soon-to-expire ones."""
        now = self.clock()
        with self.database.connection() as conn:
            expired_ids, created_task_ids = self._sweep_connection(conn, now)
        return {
            "evaluated_at": now,
            "expired_exception_ids": expired_ids,
            "review_task_ids_created": created_task_ids,
        }

    def _sweep_connection(
        self, conn: sqlite3.Connection, now: datetime
    ) -> tuple[list[str], list[str]]:
        horizon = now + timedelta(days=self.settings.review_window_days)
        expired_ids: list[str] = []
        created_task_ids: list[str] = []
        due_rows = conn.execute(
            """
            SELECT * FROM false_positive_exceptions
            WHERE status IN ('pending', 'approved') AND expires_at <= ?
            ORDER BY expires_at, id
            """,
            (to_iso(now),),
        ).fetchall()
        for exception in due_rows:
            self._expire_exception(conn, exception, now)
            expired_ids.append(exception["id"])

        expiring_rows = conn.execute(
            """
            SELECT * FROM false_positive_exceptions
            WHERE status = 'approved'
              AND expires_at > ? AND expires_at <= ?
            ORDER BY expires_at, id
            """,
            (to_iso(now), to_iso(horizon)),
        ).fetchall()
        for exception in expiring_rows:
            task_id = self._ensure_review_task(
                conn, exception, "expiring_soon", now
            )
            if task_id is not None:
                created_task_ids.append(task_id)
        return expired_ids, created_task_ids

    # ------------------------------------------------------------------
    # Helpers
    # ------------------------------------------------------------------
    def _finding_row(
        self, conn: sqlite3.Connection, finding_id: str
    ) -> sqlite3.Row:
        row = conn.execute(
            "SELECT * FROM findings WHERE id = ?", (finding_id,)
        ).fetchone()
        if row is None:
            raise DomainError(404, f"finding '{finding_id}' not found", code="not_found")
        return row

    def _finding_out(
        self,
        conn: sqlite3.Connection,
        row: sqlite3.Row,
        now: datetime,
    ) -> dict[str, Any]:
        active_id = self._active_exception_id(conn, row, now)
        return {
            "id": row["id"],
            "vulnerability_id": row["vulnerability_id"],
            "package_name": row["package_name"],
            "package_version": row["package_version"],
            "reachable": bool(row["reachable"]),
            "deployment_scope": row["deployment_scope"],
            "false_positive": active_id is not None,
            "active_exception_id": active_id,
            "invalidated_exception_ids": [],
            "created_at": from_iso(row["created_at"]),
            "updated_at": from_iso(row["updated_at"]),
        }

    def _active_exception_id(
        self,
        conn: sqlite3.Connection,
        finding: sqlite3.Row,
        now: datetime,
    ) -> str | None:
        row = conn.execute(
            """
            SELECT e.id
            FROM false_positive_exceptions e
            JOIN findings f ON f.id = e.finding_id
            WHERE e.finding_id = ?
              AND e.status = 'approved'
              AND e.expires_at > ?
              AND e.condition_reachable = f.reachable
              AND e.condition_package_version = f.package_version
              AND e.condition_deployment_scope = f.deployment_scope
            ORDER BY e.approved_at DESC
            LIMIT 1
            """,
            (finding["id"], to_iso(now)),
        ).fetchone()
        return None if row is None else row["id"]

    @staticmethod
    def _maintainer_out(row: sqlite3.Row) -> dict[str, Any]:
        return {
            "package_name": row["package_name"],
            "maintainer_id": row["maintainer_id"],
            "created_at": from_iso(row["created_at"]),
        }

    @staticmethod
    def _condition_changes_for_exception(
        exception: sqlite3.Row,
        before: sqlite3.Row,
        changes: dict[str, Any],
    ) -> list[dict[str, Any]]:
        column_names = {
            "reachable": "condition_reachable",
            "package_version": "condition_package_version",
            "deployment_scope": "condition_deployment_scope",
        }
        details: list[dict[str, Any]] = []
        for field, new_value in changes.items():
            if field not in CONDITION_FIELDS or new_value == before[field]:
                continue
            expected = exception[column_names[field]]
            if field == "reachable":
                expected = bool(expected)
            details.append(
                {"field": field, "expected": expected, "actual": new_value}
            )
        return details

    def _exception_row(
        self, conn: sqlite3.Connection, exception_id: str
    ) -> sqlite3.Row:
        row = conn.execute(
            "SELECT * FROM false_positive_exceptions WHERE id = ?",
            (exception_id,),
        ).fetchone()
        if row is None:
            raise DomainError(
                404,
                f"false-positive exception '{exception_id}' not found",
                code="not_found",
            )
        return row

    @staticmethod
    def _exception_out(row: sqlite3.Row) -> dict[str, Any]:
        return {
            "id": row["id"],
            "finding_id": row["finding_id"],
            "status": row["status"],
            "justification": row["justification"],
            "evidence": json.loads(row["evidence_json"]),
            "conditions": {
                "reachable": bool(row["condition_reachable"]),
                "package_version": row["condition_package_version"],
                "deployment_scope": row["condition_deployment_scope"],
            },
            "expires_at": from_iso(row["expires_at"]),
            "requested_by": row["requested_by"],
            "requested_at": from_iso(row["requested_at"]),
            "approved_by": row["approved_by"],
            "approved_at": (
                from_iso(row["approved_at"]) if row["approved_at"] else None
            ),
            "rejected_by": row["rejected_by"],
            "rejected_at": (
                from_iso(row["rejected_at"]) if row["rejected_at"] else None
            ),
            "decision_note": row["decision_note"],
            "expired_at": from_iso(row["expired_at"]) if row["expired_at"] else None,
            "invalidated_at": (
                from_iso(row["invalidated_at"]) if row["invalidated_at"] else None
            ),
            "invalidated_reason": row["invalidated_reason"],
            "invalidation_details": (
                json.loads(row["invalidation_details_json"])
                if row["invalidation_details_json"]
                else []
            ),
            "created_at": from_iso(row["created_at"]),
            "updated_at": from_iso(row["updated_at"]),
        }

    @staticmethod
    def _review_task_out(row: sqlite3.Row) -> dict[str, Any]:
        return {
            "id": row["id"],
            "exception_id": row["exception_id"],
            "finding_id": row["finding_id"],
            "reason": row["reason"],
            "status": row["status"],
            "assigned_to": row["assigned_to"],
            "due_at": from_iso(row["due_at"]),
            "created_at": from_iso(row["created_at"]),
            "completed_at": (
                from_iso(row["completed_at"]) if row["completed_at"] else None
            ),
            "completed_by": row["completed_by"],
            "completion_note": row["completion_note"],
            "cancelled_at": (
                from_iso(row["cancelled_at"]) if row["cancelled_at"] else None
            ),
            "cancellation_reason": row["cancellation_reason"],
        }

    @staticmethod
    def _event_out(row: sqlite3.Row) -> dict[str, Any]:
        return {
            "id": row["id"],
            "exception_id": row["exception_id"],
            "event_type": row["event_type"],
            "actor": row["actor"],
            "details": (
                json.loads(row["details_json"]) if row["details_json"] else None
            ),
            "created_at": from_iso(row["created_at"]),
        }

    def _require_maintainer(
        self, conn: sqlite3.Connection, package_name: str, maintainer_id: str
    ) -> None:
        row = conn.execute(
            """
            SELECT 1 FROM package_maintainers
            WHERE package_name = ? AND maintainer_id = ?
            """,
            (package_name, maintainer_id),
        ).fetchone()
        if row is None:
            raise DomainError(
                403,
                f"'{maintainer_id}' is not a maintainer of package '{package_name}'",
                code="maintainer_required",
            )

    @staticmethod
    def _snapshot_mismatches(
        exception: sqlite3.Row, finding: sqlite3.Row
    ) -> list[dict[str, Any]]:
        columns = {
            "reachable": ("condition_reachable", bool(finding["reachable"])),
            "package_version": (
                "condition_package_version",
                finding["package_version"],
            ),
            "deployment_scope": (
                "condition_deployment_scope",
                finding["deployment_scope"],
            ),
        }
        mismatches: list[dict[str, Any]] = []
        for field, (column, actual) in columns.items():
            expected = exception[column]
            if field == "reachable":
                expected = bool(expected)
            if expected != actual:
                mismatches.append(
                    {"field": field, "expected": expected, "actual": actual}
                )
        return mismatches

    def _invalidate_exception(
        self,
        conn: sqlite3.Connection,
        exception: sqlite3.Row,
        reasons: list[str],
        details: list[dict[str, Any]],
        now: datetime,
        *,
        actor: str,
    ) -> None:
        conn.execute(
            """
            UPDATE false_positive_exceptions
            SET status = 'invalidated', invalidated_at = ?,
                invalidated_reason = ?, invalidation_details_json = ?,
                updated_at = ?
            WHERE id = ?
            """,
            (
                to_iso(now),
                ",".join(dict.fromkeys(reasons)),
                json.dumps(details, ensure_ascii=False),
                to_iso(now),
                exception["id"],
            ),
        )
        conn.execute(
            """
            UPDATE review_tasks
            SET status = 'cancelled', cancelled_at = ?,
                cancellation_reason = 'exception_invalidated'
            WHERE exception_id = ? AND status = 'open'
            """,
            (to_iso(now), exception["id"]),
        )
        self._record_event(
            conn,
            exception["id"],
            "invalidated",
            actor,
            {"reasons": reasons, "details": details},
            now,
        )

    def _expire_exception(
        self,
        conn: sqlite3.Connection,
        exception: sqlite3.Row,
        now: datetime,
    ) -> None:
        conn.execute(
            """
            UPDATE false_positive_exceptions
            SET status = 'expired', expired_at = ?, updated_at = ?
            WHERE id = ?
            """,
            (to_iso(now), to_iso(now), exception["id"]),
        )
        self._record_event(
            conn,
            exception["id"],
            "expired",
            "system:expiry_sweep",
            {"expires_at": exception["expires_at"]},
            now,
        )
        if exception["status"] == "approved":
            self._ensure_review_task(conn, exception, "expired", now)

    def _ensure_review_task(
        self,
        conn: sqlite3.Connection,
        exception: sqlite3.Row,
        reason: str,
        now: datetime,
    ) -> str | None:
        existing = conn.execute(
            """
            SELECT id FROM review_tasks
            WHERE exception_id = ?
            ORDER BY created_at, id
            LIMIT 1
            """,
            (exception["id"],),
        ).fetchone()
        if existing is not None:
            return None
        task_id = f"rt_{uuid4().hex}"
        assigned_to = exception["review_assignee"] or exception["requested_by"]
        try:
            conn.execute(
                """
                INSERT INTO review_tasks (
                    id, exception_id, finding_id, reason, status, assigned_to,
                    due_at, created_at
                ) VALUES (?, ?, ?, ?, 'open', ?, ?, ?)
                """,
                (
                    task_id,
                    exception["id"],
                    exception["finding_id"],
                    reason,
                    assigned_to,
                    exception["expires_at"],
                    to_iso(now),
                ),
            )
        except sqlite3.IntegrityError:
            return None
        self._record_event(
            conn,
            exception["id"],
            "review_task_created",
            "system:expiry_sweep",
            {"task_id": task_id, "reason": reason},
            now,
        )
        return task_id

    def _record_event(
        self,
        conn: sqlite3.Connection,
        exception_id: str,
        event_type: str,
        actor: str | None,
        details: dict[str, Any],
        now: datetime,
    ) -> None:
        conn.execute(
            """
            INSERT INTO exception_events (
                exception_id, event_type, actor, details_json, created_at
            ) VALUES (?, ?, ?, ?, ?)
            """,
            (
                exception_id,
                event_type,
                actor,
                json.dumps(details, ensure_ascii=False),
                to_iso(now),
            ),
        )

    @staticmethod
    def _as_utc(value: datetime) -> datetime:
        from datetime import UTC

        if value.tzinfo is None:
            return value.replace(tzinfo=UTC)
        return value.astimezone(UTC)
