from __future__ import annotations

import os
from contextlib import asynccontextmanager
from pathlib import Path

from fastapi import Depends, FastAPI, Query, Request
from fastapi.responses import FileResponse, JSONResponse
from fastapi.staticfiles import StaticFiles

from app.database import Database
from app.errors import ConflictError, InvalidOperationError, NotFoundError, TriageError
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
from app.service import TriageService


BASE_DIR = Path(__file__).resolve().parent
STATIC_DIR = BASE_DIR / "static"
DEFAULT_DB_PATH = BASE_DIR.parent / "data" / "triage.db"


def create_app(database_path: str | Path | None = None) -> FastAPI:
    db_path = database_path or os.getenv("TRIAGE_DB_PATH") or DEFAULT_DB_PATH
    database = Database(db_path)
    service = TriageService(database)

    @asynccontextmanager
    async def lifespan(app: FastAPI):
        database.initialize()
        yield

    app = FastAPI(
        title="漏洞分诊工作台",
        version="0.1.0",
        description="多来源别名案件的人工确认合并、证据对比与可追溯拆分。",
        lifespan=lifespan,
    )
    app.state.database = database
    app.state.service = service

    def get_service(request: Request) -> TriageService:
        return request.app.state.service

    @app.exception_handler(TriageError)
    async def triage_error_handler(
        _request: Request, exc: TriageError
    ) -> JSONResponse:
        if isinstance(exc, NotFoundError):
            status_code = 404
        elif isinstance(exc, ConflictError):
            status_code = 409
        else:
            status_code = 400
        return JSONResponse(
            status_code=status_code,
            content={
                "error": exc.__class__.__name__,
                "detail": str(exc),
            },
        )

    @app.exception_handler(InvalidOperationError)
    async def invalid_operation_handler(
        _request: Request, exc: InvalidOperationError
    ) -> JSONResponse:
        return JSONResponse(
            status_code=400,
            content={"error": "InvalidOperationError", "detail": str(exc)},
        )

    @app.get("/api/health")
    def health() -> dict[str, str]:
        return {"status": "ok"}

    @app.get("/api/cases")
    def list_cases(
        include_merged: bool = Query(default=False),
        svc: TriageService = Depends(get_service),
    ):
        return svc.list_cases(include_merged=include_merged)

    @app.post("/api/cases", status_code=201)
    def create_case(
        payload: CaseCreate,
        svc: TriageService = Depends(get_service),
    ):
        return svc.create_case(payload)

    @app.get("/api/cases/{case_id}")
    def get_case(
        case_id: int,
        svc: TriageService = Depends(get_service),
    ):
        return svc.get_case(case_id)

    @app.post("/api/cases/{case_id}/source-records", status_code=201)
    def add_source_record(
        case_id: int,
        payload: SourceRecordCreate,
        svc: TriageService = Depends(get_service),
    ):
        return svc.add_source_record(case_id, payload)

    @app.post(
        "/api/cases/{case_id}/source-records/{record_id}/aliases",
        status_code=201,
    )
    def add_alias(
        case_id: int,
        record_id: int,
        payload: AliasCreate,
        svc: TriageService = Depends(get_service),
    ):
        return svc.add_alias(case_id, record_id, payload)

    @app.post("/api/cases/{case_id}/comments", status_code=201)
    def add_comment(
        case_id: int,
        payload: CommentCreate,
        svc: TriageService = Depends(get_service),
    ):
        return svc.add_comment(case_id, payload)

    @app.post("/api/cases/{case_id}/assignee")
    def assign_case(
        case_id: int,
        payload: AssignRequest,
        svc: TriageService = Depends(get_service),
    ):
        return svc.assign_case(case_id, payload)

    @app.post("/api/cases/{case_id}/status")
    def set_status(
        case_id: int,
        payload: CaseStatusRequest,
        svc: TriageService = Depends(get_service),
    ):
        return svc.set_status(case_id, payload)

    @app.get("/api/merge-suggestions")
    def list_suggestions(
        status: str | None = Query(default="pending"),
        svc: TriageService = Depends(get_service),
    ):
        return svc.list_suggestions(status=status)

    @app.get("/api/merge-suggestions/{suggestion_id}")
    def get_suggestion(
        suggestion_id: int,
        svc: TriageService = Depends(get_service),
    ):
        return svc.get_suggestion(suggestion_id)

    @app.post("/api/merge-suggestions/{suggestion_id}/confirm")
    def confirm_suggestion(
        suggestion_id: int,
        payload: ConfirmSuggestionRequest,
        svc: TriageService = Depends(get_service),
    ):
        return svc.confirm_suggestion(suggestion_id, payload)

    @app.post("/api/merge-suggestions/{suggestion_id}/reject")
    def reject_suggestion(
        suggestion_id: int,
        payload: RejectSuggestionRequest,
        svc: TriageService = Depends(get_service),
    ):
        return svc.reject_suggestion(suggestion_id, payload)

    @app.post("/api/cases/merge")
    def merge_cases(
        payload: MergeRequest,
        svc: TriageService = Depends(get_service),
    ):
        return svc.merge_cases(payload)

    @app.post("/api/cases/{case_id}/split")
    def split_case(
        case_id: int,
        payload: SplitRequest,
        svc: TriageService = Depends(get_service),
    ):
        return svc.split_case(case_id, payload)

    @app.post("/api/merges/{merge_id}/undo")
    def undo_merge(
        merge_id: int,
        payload: UndoMergeRequest,
        svc: TriageService = Depends(get_service),
    ):
        return svc.undo_merge(merge_id, payload)

    app.mount("/static", StaticFiles(directory=STATIC_DIR), name="static")

    @app.get("/", include_in_schema=False)
    def workbench() -> FileResponse:
        return FileResponse(STATIC_DIR / "index.html")

    return app


app = create_app()
