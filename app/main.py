from __future__ import annotations

import json
from pathlib import Path
from typing import Literal

from fastapi import FastAPI, Request
from fastapi.responses import FileResponse, JSONResponse
from pydantic import BaseModel

from app.config import load_settings
from app.db import Database
from app.domain import LOCAL_TO_REMOTE, MAPPED_FIELDS
from app.repository import (
    NotFoundError,
    RevisionConflictError,
    case_payload,
    conflict_payload,
    get_case,
    get_conflict,
    get_link,
    get_remote_ticket,
    list_cases,
    list_conflicts,
    list_remote_tickets,
    remote_payload,
    update_local_case,
    update_remote_ticket,
)
from app.schemas import (
    CaseOut,
    CasePatch,
    ConflictOut,
    ConflictResolve,
    RemoteTicketOut,
    RemoteTicketPatch,
    SyncAllResult,
    SyncResult,
    TicketLinkOut,
)
from app.services.sync import SyncService


class FieldMapping(BaseModel):
    local_to_remote: dict[str, str]
    remote_to_local: dict[str, str]
    fields: list[str]


def create_app(
    database_path: Path | str | None = None,
    fixture_dir: Path | str | None = None,
) -> FastAPI:
    settings = load_settings(database_path, fixture_dir)
    database = Database(settings.database_path)
    database.initialize(settings.fixture_dir)
    sync_service = SyncService(database)

    app = FastAPI(
        title="漏洞分诊工作台 · 工单双向同步",
        version="0.1.0",
        description="负责人、期限、状态和证据编号在本地案件与外部工单间双向同步。",
    )
    app.state.database = database

    @app.exception_handler(NotFoundError)
    async def not_found_handler(_: Request, exc: NotFoundError) -> JSONResponse:
        return JSONResponse(status_code=404, content={"detail": str(exc)})

    @app.exception_handler(RevisionConflictError)
    async def revision_conflict_handler(
        _: Request, exc: RevisionConflictError
    ) -> JSONResponse:
        return JSONResponse(status_code=409, content={"detail": str(exc)})

    @app.exception_handler(ValueError)
    async def value_error_handler(_: Request, exc: ValueError) -> JSONResponse:
        return JSONResponse(status_code=422, content={"detail": str(exc)})

    @app.get("/", include_in_schema=False)
    def dashboard() -> FileResponse:
        return FileResponse(Path(__file__).parent / "static" / "index.html")

    @app.get("/health")
    def health() -> dict[str, str]:
        with database.read() as connection:
            connection.execute("SELECT 1").fetchone()
        return {"status": "ok"}

    @app.get("/api/field-mapping", response_model=FieldMapping)
    def field_mapping() -> dict:
        return {
            "local_to_remote": LOCAL_TO_REMOTE,
            "remote_to_local": {value: key for key, value in LOCAL_TO_REMOTE.items()},
            "fields": list(MAPPED_FIELDS),
        }

    @app.get("/api/cases", response_model=list[CaseOut])
    def cases() -> list[dict]:
        with database.read() as connection:
            return [
                case_payload(connection, row)
                for row in list_cases(connection)
            ]

    @app.get("/api/cases/{case_id}", response_model=CaseOut)
    def case_detail(case_id: str) -> dict:
        with database.read() as connection:
            return case_payload(connection, get_case(connection, case_id))

    @app.patch("/api/cases/{case_id}", response_model=CaseOut)
    def patch_case(case_id: str, patch: CasePatch) -> dict:
        updates: dict[str, str | None] = {}
        for field in patch.model_fields_set:
            value = getattr(patch, field)
            if hasattr(value, "isoformat") and not isinstance(value, str):
                value = value.isoformat()
            updates[field] = value.value if hasattr(value, "value") else value
        with database.transaction() as connection:
            case, _ = update_local_case(connection, case_id, updates)
            return case_payload(connection, case)

    @app.post("/api/cases/{case_id}/sync", response_model=SyncResult)
    def sync_case(case_id: str) -> dict:
        return sync_service.sync_case(case_id)

    @app.post("/api/sync", response_model=SyncAllResult)
    def sync_all() -> dict:
        return {"results": sync_service.sync_all()}

    @app.get("/api/tickets", response_model=list[RemoteTicketOut])
    def tickets() -> list[dict]:
        with database.read() as connection:
            return [
                remote_payload(row) for row in list_remote_tickets(connection)
            ]

    @app.get("/api/tickets/{ticket_id}", response_model=RemoteTicketOut)
    def ticket_detail(ticket_id: str) -> dict:
        with database.read() as connection:
            return remote_payload(get_remote_ticket(connection, ticket_id))

    @app.patch("/api/tickets/{ticket_id}", response_model=RemoteTicketOut)
    def patch_remote_ticket(ticket_id: str, patch: RemoteTicketPatch) -> dict:
        updates: dict[str, str | None] = {}
        field_map = {
            "owner": "assignee",
            "deadline": "due_date",
            "status": "status",
            "evidence_number": "evidence_id",
        }
        for field in patch.model_fields_set - {"actor"}:
            value = getattr(patch, field)
            if hasattr(value, "isoformat") and not isinstance(value, str):
                value = value.isoformat()
            updates[field_map[field]] = (
                value.value if hasattr(value, "value") else value
            )
        with database.transaction() as connection:
            ticket, _ = update_remote_ticket(
                connection, ticket_id, updates, patch.actor
            )
            return remote_payload(ticket)

    @app.get("/api/conflicts", response_model=list[ConflictOut])
    def conflicts(
        status: Literal["open", "resolved", "all"] = "open",
    ) -> list[dict]:
        with database.read() as connection:
            rows = list_conflicts(connection, None if status == "all" else status)
            return [conflict_payload(row) for row in rows]

    @app.get("/api/conflicts/{conflict_id}", response_model=ConflictOut)
    def conflict_detail(conflict_id: int) -> dict:
        with database.read() as connection:
            return conflict_payload(get_conflict(connection, conflict_id))

    @app.post("/api/conflicts/{conflict_id}/resolve", response_model=ConflictOut)
    def resolve(conflict_id: int, request: ConflictResolve) -> dict:
        result = sync_service.resolve(conflict_id, request.strategy, request.values)
        return conflict_payload(result["conflict"])

    @app.get("/api/cases/{case_id}/link", response_model=TicketLinkOut)
    def case_link(case_id: str) -> dict:
        with database.read() as connection:
            get_case(connection, case_id)
            link = get_link(connection, case_id)
            if link is None:
                raise NotFoundError(f"案件尚未关联工单: {case_id}")
            return {
                "ticket_id": link["ticket_id"],
                "remote_revision": link["remote_revision"],
                "last_synced_at": link["last_synced_at"],
                "baseline": json.loads(link["baseline_json"]),
            }

    return app


app = create_app()
