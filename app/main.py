from __future__ import annotations

import os
import sqlite3
from contextlib import asynccontextmanager
from pathlib import Path
from typing import Annotated

from fastapi import Depends, FastAPI, HTTPException, Request

from app.database import connect, init_db
from app.importer import import_payload
from app.schemas import (
    AssignmentOverrideIn,
    CaseOut,
    ImportPayload,
    ImportResultOut,
    SuggestionOut,
)
from app.workbench import (
    clear_manual_override,
    get_case,
    get_suggestion,
    list_cases,
    set_manual_override,
)


def _get_connection(request: Request):
    connection = connect(request.app.state.db_path)
    try:
        yield connection
    finally:
        connection.close()


Connection = Annotated[sqlite3.Connection, Depends(_get_connection)]


def create_app(db_path: str | Path | None = None) -> FastAPI:
    resolved_db_path = Path(
        db_path or os.getenv("TRIAGE_DB_PATH", "data/triage.db")
    )

    @asynccontextmanager
    async def lifespan(application: FastAPI):
        init_db(application.state.db_path)
        yield

    application = FastAPI(
        title="Vulnerability Triage Workbench",
        version="0.1.0",
        description=(
            "Import vulnerability cases and rank assignees using team, "
            "package, repository, and recent maintenance signals."
        ),
        lifespan=lifespan,
    )
    application.state.db_path = resolved_db_path

    @application.get("/")
    def index() -> dict[str, str]:
        return {
            "service": "vulnerability-triage-workbench",
            "docs": "/docs",
            "health": "/health",
        }

    @application.get("/health")
    def health() -> dict[str, str]:
        return {"status": "ok"}

    @application.post("/api/import", response_model=ImportResultOut)
    def import_data(
        payload: ImportPayload,
        connection: Connection,
    ) -> ImportResultOut:
        try:
            return import_payload(connection, payload)
        except ValueError as error:
            raise HTTPException(status_code=422, detail=str(error)) from error

    @application.get("/api/cases", response_model=list[CaseOut])
    def cases(connection: Connection) -> list[CaseOut]:
        return list_cases(connection)

    @application.get("/api/cases/{case_id}", response_model=CaseOut)
    def case_detail(case_id: str, connection: Connection) -> CaseOut:
        try:
            return get_case(connection, case_id)
        except LookupError as error:
            raise HTTPException(status_code=404, detail=str(error)) from error

    @application.get(
        "/api/cases/{case_id}/suggestion",
        response_model=SuggestionOut,
    )
    @application.get(
        "/api/cases/{case_id}/assignee-suggestion",
        response_model=SuggestionOut,
        include_in_schema=False,
    )
    def case_suggestion(case_id: str, connection: Connection) -> SuggestionOut:
        try:
            return get_suggestion(connection, case_id)
        except LookupError as error:
            raise HTTPException(status_code=404, detail=str(error)) from error

    @application.put("/api/cases/{case_id}/assignee", response_model=CaseOut)
    @application.put("/api/cases/{case_id}/assignment", response_model=CaseOut)
    @application.put("/api/cases/{case_id}/override", response_model=CaseOut)
    def override_assignee(
        case_id: str,
        payload: AssignmentOverrideIn,
        connection: Connection,
    ) -> CaseOut:
        try:
            if payload.assignee_id is None:
                return clear_manual_override(connection, case_id)
            return set_manual_override(
                connection,
                case_id,
                payload.assignee_id,
                reason=payload.reason,
                overridden_by=payload.overridden_by,
            )
        except LookupError as error:
            raise HTTPException(status_code=404, detail=str(error)) from error
        except ValueError as error:
            raise HTTPException(status_code=422, detail=str(error)) from error

    @application.delete(
        "/api/cases/{case_id}/assignee",
        response_model=CaseOut,
    )
    @application.delete(
        "/api/cases/{case_id}/assignment",
        response_model=CaseOut,
        include_in_schema=False,
    )
    @application.delete(
        "/api/cases/{case_id}/override",
        response_model=CaseOut,
        include_in_schema=False,
    )
    def remove_override(case_id: str, connection: Connection) -> CaseOut:
        try:
            return clear_manual_override(connection, case_id)
        except LookupError as error:
            raise HTTPException(status_code=404, detail=str(error)) from error

    return application


app = create_app()

