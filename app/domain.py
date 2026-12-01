from __future__ import annotations

from typing import Any


MAPPED_FIELDS = ("assignee", "due_date", "status", "evidence_id")
LOCAL_TO_REMOTE = {
    "assignee": "owner",
    "due_date": "deadline",
    "status": "status",
    "evidence_id": "evidence_number",
}
REMOTE_TO_LOCAL = {remote: local for local, remote in LOCAL_TO_REMOTE.items()}


def local_snapshot(row: Any) -> dict[str, str | None]:
    return {field: row[field] for field in MAPPED_FIELDS}


def remote_snapshot(row: Any) -> dict[str, str | None]:
    return {
        local_field: row[remote_field]
        for local_field, remote_field in LOCAL_TO_REMOTE.items()
    }


def to_remote_fields(snapshot: dict[str, str | None]) -> dict[str, str | None]:
    return {
        LOCAL_TO_REMOTE[local_field]: snapshot[local_field]
        for local_field in MAPPED_FIELDS
    }


def changed_fields(
    current: dict[str, str | None],
    baseline: dict[str, str | None],
) -> set[str]:
    return {field for field in MAPPED_FIELDS if current[field] != baseline[field]}
