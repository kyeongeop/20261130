"""FastAPI entry point for the vulnerability triage workbench."""

from __future__ import annotations

import os
from contextlib import asynccontextmanager
from pathlib import Path
from urllib.parse import quote

from fastapi import FastAPI, Form, Request
from fastapi.responses import HTMLResponse, JSONResponse, RedirectResponse
from fastapi.staticfiles import StaticFiles
from fastapi.templating import Jinja2Templates

from app.db import Database
from app.domain import (
    EVIDENCE_HINTS,
    EVIDENCE_KINDS,
    EVIDENCE_LABELS,
    SEVERITY_LABELS,
    STATUS_LABELS,
)
from app.services import (
    NotFoundError,
    WorkbenchError,
    add_evidence,
    attempt_closure,
    evidence_snapshot,
    get_reviews,
    get_vulnerability,
    list_evidence,
    list_vulnerabilities,
)

ROOT = Path(__file__).resolve().parent.parent
TEMPLATES = Jinja2Templates(directory=ROOT / "app" / "templates")


def create_app(
    database_path: str | Path | None = None,
    fixtures_path: str | Path | None = None,
) -> FastAPI:
    db_file = Path(
        database_path or os.environ.get("TRIAGE_DB_PATH", ROOT / "data" / "triage.db")
    )
    seed_file = Path(
        fixtures_path
        or os.environ.get(
            "TRIAGE_FIXTURES_PATH", ROOT / "fixtures" / "vulnerabilities.json"
        )
    )
    database = Database(db_file, seed_file if seed_file.exists() else None)

    @asynccontextmanager
    async def lifespan(application: FastAPI):
        application.state.db.initialize()
        yield

    app = FastAPI(title="漏洞分诊工作台", lifespan=lifespan)
    app.state.db = database
    app.mount("/static", StaticFiles(directory=ROOT / "app" / "static"), name="static")

    def context(request: Request, **values: object) -> dict[str, object]:
        return {
            "request": request,
            "status_labels": STATUS_LABELS,
            "severity_labels": SEVERITY_LABELS,
            "evidence_labels": EVIDENCE_LABELS,
            "evidence_hints": EVIDENCE_HINTS,
            "evidence_kinds": EVIDENCE_KINDS,
            **values,
        }

    def closure_context(
        request: Request,
        connection,
        vulnerability_id: int,
        *,
        notice: str | None = None,
        error: str | None = None,
    ) -> dict[str, object]:
        vulnerability = get_vulnerability(connection, vulnerability_id)
        evidence = list_evidence(connection, vulnerability_id)
        return context(
            request,
            vulnerability=vulnerability,
            evidence=evidence,
            snapshot=evidence_snapshot(evidence),
            reviews=get_reviews(connection, vulnerability_id),
            notice=notice,
            error=error,
        )

    @app.exception_handler(WorkbenchError)
    async def workbench_error_handler(_: Request, exc: WorkbenchError) -> JSONResponse:
        return JSONResponse({"detail": str(exc)}, status_code=exc.status_code)

    @app.get("/health", response_class=JSONResponse)
    def health() -> dict[str, str]:
        return {"status": "ok"}

    @app.get("/", response_class=HTMLResponse)
    def dashboard(request: Request):
        with database.session() as connection:
            vulnerabilities = list_vulnerabilities(connection)
        counts = {status: 0 for status in STATUS_LABELS}
        for vulnerability in vulnerabilities:
            counts[vulnerability["status"]] += 1
        return TEMPLATES.TemplateResponse(
            request=request,
            name="index.html",
            context=context(
                request,
                vulnerabilities=vulnerabilities,
                counts=counts,
                total=len(vulnerabilities),
            ),
        )

    @app.get("/vulnerabilities/{vulnerability_id}", response_class=HTMLResponse)
    def vulnerability_detail(request: Request, vulnerability_id: int):
        with database.session() as connection:
            vulnerability = get_vulnerability(connection, vulnerability_id)
            evidence = list_evidence(connection, vulnerability_id)
            reviews = get_reviews(connection, vulnerability_id)
        return TEMPLATES.TemplateResponse(
            request=request,
            name="detail.html",
            context=context(
                request,
                vulnerability=vulnerability,
                evidence=evidence,
                snapshot=evidence_snapshot(evidence),
                reviews=reviews,
            ),
        )

    @app.get("/vulnerabilities/{vulnerability_id}/close", response_class=HTMLResponse)
    def closure_page(
        request: Request,
        vulnerability_id: int,
        notice: str | None = None,
    ):
        with database.session() as connection:
            page = closure_context(
                request, connection, vulnerability_id, notice=notice
            )
        return TEMPLATES.TemplateResponse(
            request=request, name="closure.html", context=page
        )

    @app.post("/vulnerabilities/{vulnerability_id}/evidence")
    def create_evidence(
        request: Request,
        vulnerability_id: int,
        kind: str = Form(...),
        reference: str = Form(""),
        detail: str = Form(""),
    ):
        with database.session() as connection:
            try:
                add_evidence(
                    connection,
                    vulnerability_id,
                    kind=kind,
                    reference=reference,
                    detail=detail,
                )
            except NotFoundError as exc:
                return JSONResponse(
                    {"detail": str(exc)}, status_code=exc.status_code
                )
            except WorkbenchError as exc:
                page = closure_context(
                    request, connection, vulnerability_id, error=str(exc)
                )
                return TEMPLATES.TemplateResponse(
                    request=request,
                    name="closure.html",
                    context=page,
                    status_code=exc.status_code,
                )
        target = f"/vulnerabilities/{vulnerability_id}/close"
        return RedirectResponse(
            f"{target}?notice={quote('证据已加入闭环材料')}",
            status_code=303,
        )

    @app.post("/vulnerabilities/{vulnerability_id}/closure")
    @app.post("/vulnerabilities/{vulnerability_id}/close")
    def submit_closure(
        request: Request,
        vulnerability_id: int,
        decision_note: str = Form(""),
    ):
        with database.session() as connection:
            try:
                result = attempt_closure(
                    connection,
                    vulnerability_id,
                    note=decision_note,
                )
            except NotFoundError as exc:
                return JSONResponse(
                    {"detail": str(exc)}, status_code=exc.status_code
                )
            except WorkbenchError as exc:
                page = closure_context(
                    request, connection, vulnerability_id, error=str(exc)
                )
                return TEMPLATES.TemplateResponse(
                    request=request,
                    name="closure.html",
                    context=page,
                    status_code=exc.status_code,
                )

        if result["outcome"] == "closed":
            notice = "四类修复证据已齐备，漏洞已关闭"
        else:
            labels = "、".join(EVIDENCE_LABELS[kind] for kind in result["missing"])
            notice = f"证据不完整，已进入待复核；缺少：{labels}"
        target = f"/vulnerabilities/{vulnerability_id}/close"
        return RedirectResponse(
            f"{target}?notice={quote(notice)}",
            status_code=303,
        )

    return app


app = create_app()
