from __future__ import annotations

import json
import sqlite3
from typing import Any

from app.db import Database
from app.domain import MAPPED_FIELDS, changed_fields, local_snapshot, remote_snapshot
from app.repository import (
    RevisionConflictError,
    conflict_payload,
    create_conflict,
    create_remote_ticket,
    get_case,
    get_conflict,
    get_link,
    get_remote_ticket,
    get_remote_ticket_by_case_no,
    list_cases,
    record_event,
    resolve_conflict,
    update_local_case,
    update_remote_ticket,
    upsert_link,
)


class SyncService:
    def __init__(self, database: Database) -> None:
        self.database = database

    def sync_case(self, case_id: str) -> dict[str, Any]:
        with self.database.transaction() as connection:
            case = get_case(connection, case_id)
            link = get_link(connection, case_id)
            if link is None:
                return self._initialize_link(connection, case)
            return self._sync_linked(connection, case, link)

    def sync_all(self) -> list[dict[str, Any]]:
        with self.database.read() as connection:
            case_ids = [row["id"] for row in list_cases(connection)]
        return [self.sync_case(case_id) for case_id in case_ids]

    def _initialize_link(
        self, connection: sqlite3.Connection, case: sqlite3.Row
    ) -> dict[str, Any]:
        local = local_snapshot(case)
        remote = get_remote_ticket_by_case_no(connection, case["case_no"])
        if remote is None:
            ticket_id = self._new_ticket_id(connection, case["case_no"])
            remote = create_remote_ticket(
                connection,
                ticket_id,
                case["case_no"],
                case["title"],
                local,
            )
            link = upsert_link(
                connection, case["id"], ticket_id, local, remote["revision"]
            )
            record_event(
                connection,
                case["id"],
                ticket_id,
                "local_to_remote",
                "created",
                {"fields": list(MAPPED_FIELDS)},
            )
            return self._result(case, link, remote, "created", set())

        remote_values = remote_snapshot(remote)
        if remote_values == local:
            link = upsert_link(
                connection, case["id"], remote["ticket_id"], local, remote["revision"]
            )
            record_event(
                connection, case["id"], remote["ticket_id"], "none", "linked", {}
            )
            return self._result(case, link, remote, "linked", set())

        fields = {
            field for field in MAPPED_FIELDS if local[field] != remote_values[field]
        }
        conflict, created = create_conflict(
            connection,
            case["id"],
            remote["ticket_id"],
            local,
            remote_values,
            remote_values,
            fields,
        )
        upsert_link(
            connection,
            case["id"],
            remote["ticket_id"],
            remote_values,
            remote["revision"],
        )
        action = "conflict" if created else "conflict_open"
        record_event(
            connection,
            case["id"],
            remote["ticket_id"],
            "bidirectional",
            action,
            {"fields": sorted(fields)},
        )
        return {
            "case_id": case["id"],
            "ticket_id": remote["ticket_id"],
            "action": action,
            "changed_fields": sorted(fields),
            "remote_revision": remote["revision"],
            "conflict": conflict_payload(conflict),
        }

    def _sync_linked(
        self,
        connection: sqlite3.Connection,
        case: sqlite3.Row,
        link: sqlite3.Row,
    ) -> dict[str, Any]:
        remote = get_remote_ticket(connection, link["ticket_id"])
        baseline = json.loads(link["baseline_json"])
        local = local_snapshot(case)
        remote_values = remote_snapshot(remote)
        local_changes = changed_fields(local, baseline)
        remote_changes = changed_fields(remote_values, baseline)

        open_conflict = connection.execute(
            "SELECT * FROM conflicts WHERE ticket_id = ? AND status = 'open'",
            (remote["ticket_id"],),
        ).fetchone()
        if open_conflict is not None:
            return {
                "case_id": case["id"],
                "ticket_id": remote["ticket_id"],
                "action": "conflict_open",
                "changed_fields": sorted(local_changes | remote_changes),
                "remote_revision": remote["revision"],
                "conflict": conflict_payload(open_conflict),
            }

        divergent = {
            field
            for field in local_changes & remote_changes
            if local[field] != remote_values[field]
        }
        if divergent:
            conflict, _ = create_conflict(
                connection,
                case["id"],
                remote["ticket_id"],
                local,
                remote_values,
                baseline,
                divergent,
            )
            record_event(
                connection,
                case["id"],
                remote["ticket_id"],
                "bidirectional",
                "conflict",
                {"fields": sorted(divergent)},
            )
            return {
                "case_id": case["id"],
                "ticket_id": remote["ticket_id"],
                "action": "conflict",
                "changed_fields": sorted(local_changes | remote_changes),
                "remote_revision": remote["revision"],
                "conflict": conflict_payload(conflict),
            }

        if not local_changes and not remote_changes:
            link = upsert_link(
                connection,
                case["id"],
                remote["ticket_id"],
                local,
                remote["revision"],
            )
            record_event(
                connection, case["id"], remote["ticket_id"], "none", "in_sync", {}
            )
            return self._result(case, link, remote, "in_sync", set())

        if local_changes and not remote_changes:
            updates = {field: local[field] for field in local_changes}
            remote, changed = update_remote_ticket(
                connection,
                remote["ticket_id"],
                updates,
                "vulnerability-triage",
                expected_revision=remote["revision"],
            )
            link = upsert_link(
                connection,
                case["id"],
                remote["ticket_id"],
                local,
                remote["revision"],
            )
            record_event(
                connection,
                case["id"],
                remote["ticket_id"],
                "local_to_remote",
                "pushed",
                {"fields": sorted(changed)},
            )
            return self._result(case, link, remote, "pushed", changed)

        if remote_changes and not local_changes:
            updates = {field: remote_values[field] for field in remote_changes}
            case, changed = update_local_case(connection, case["id"], updates)
            link = upsert_link(
                connection,
                case["id"],
                remote["ticket_id"],
                remote_values,
                remote["revision"],
            )
            record_event(
                connection,
                case["id"],
                remote["ticket_id"],
                "remote_to_local",
                "pulled",
                {"fields": sorted(changed)},
            )
            return self._result(case, link, remote, "pulled", changed)

        converged = dict(baseline)
        for field in local_changes | remote_changes:
            converged[field] = (
                local[field]
                if local[field] == remote_values[field]
                else local[field] if field in local_changes else remote_values[field]
            )
        local_updates = {
            field: converged[field]
            for field in remote_changes
            if local[field] != converged[field]
        }
        remote_updates = {
            field: converged[field]
            for field in local_changes
            if remote_values[field] != converged[field]
        }
        if local_updates:
            case, _ = update_local_case(connection, case["id"], local_updates)
        if remote_updates:
            remote, _ = update_remote_ticket(
                connection,
                remote["ticket_id"],
                remote_updates,
                "vulnerability-triage",
                expected_revision=remote["revision"],
            )
        link = upsert_link(
            connection,
            case["id"],
            remote["ticket_id"],
            converged,
            remote["revision"],
        )
        record_event(
            connection,
            case["id"],
            remote["ticket_id"],
            "bidirectional",
            "merged",
            {"fields": sorted(local_changes | remote_changes)},
        )
        return self._result(
            case, link, remote, "merged", local_changes | remote_changes
        )

    def resolve(
        self,
        conflict_id: int,
        strategy: str | None,
        values: dict[str, str | None] | None,
    ) -> dict[str, Any]:
        with self.database.transaction() as connection:
            conflict = get_conflict(connection, conflict_id)
            if conflict["status"] != "open":
                raise RevisionConflictError("冲突已经处理，不能重复合并")
            local_version = json.loads(conflict["local_snapshot_json"])
            remote_version = json.loads(conflict["remote_snapshot_json"])
            if strategy == "remote":
                merged = dict(remote_version)
            elif strategy == "local":
                merged = dict(local_version)
            else:
                merged = dict(local_version)
            if values:
                merged.update(values)
            for field in ("assignee", "status", "evidence_id"):
                if not merged.get(field):
                    raise ValueError(f"人工合并结果缺少字段: {field}")

            case, _ = update_local_case(connection, conflict["case_id"], merged)
            remote = get_remote_ticket(connection, conflict["ticket_id"])
            remote, _ = update_remote_ticket(
                connection,
                remote["ticket_id"],
                merged,
                "manual-merge",
                expected_revision=remote["revision"],
            )
            link = upsert_link(
                connection,
                case["id"],
                remote["ticket_id"],
                merged,
                remote["revision"],
            )
            conflict = resolve_conflict(connection, conflict_id, merged)
            record_event(
                connection,
                case["id"],
                remote["ticket_id"],
                "bidirectional",
                "conflict_resolved",
                {"fields": sorted(MAPPED_FIELDS), "strategy": strategy or "manual"},
            )
            return {
                "conflict": conflict,
                "case": case,
                "remote_ticket": remote,
                "link": link,
            }

    @staticmethod
    def _new_ticket_id(connection: sqlite3.Connection, case_no: str) -> str:
        base = f"TKT-{case_no}"
        candidate = base
        suffix = 2
        while connection.execute(
            "SELECT 1 FROM remote_tickets WHERE ticket_id = ?", (candidate,)
        ).fetchone():
            candidate = f"{base}-{suffix}"
            suffix += 1
        return candidate

    @staticmethod
    def _result(
        case: sqlite3.Row,
        link: sqlite3.Row,
        remote: sqlite3.Row,
        action: str,
        fields: set[str],
    ) -> dict[str, Any]:
        return {
            "case_id": case["id"],
            "ticket_id": remote["ticket_id"],
            "action": action,
            "changed_fields": sorted(fields),
            "remote_revision": remote["revision"],
            "conflict": None,
        }
