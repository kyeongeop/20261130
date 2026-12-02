"""FastAPI application for advisory imports and case triage."""

from __future__ import annotations

import json
import os
from pathlib import Path

from fastapi import FastAPI, HTTPException, Query
from pydantic import BaseModel, Field

from app import repository
from app.importer_service import ImportReport, import_file
from app.importers import known_sources


DEFAULT_DB_PATH = Path("data/vuln_workbench.db")


def db_path() -> Path:
    return Path(os.environ.get("VULN_DB_PATH", DEFAULT_DB_PATH))


class ImportRequest(BaseModel):
    source: str = Field(
        description=f"One of: {', '.join(known_sources())}"
    )
    file_path: str = Field(description="Local advisory file path")


app = FastAPI(
    title="Vulnerability Triage Workbench",
    version="0.1.0",
    description=(
        "Import heterogeneous vulnerability advisories into unified cases."
    ),
)


@app.get("/health")
def health() -> dict[str, str]:
    return {"status": "ok"}


@app.get("/sources")
def sources() -> dict[str, list[str]]:
    return {"sources": known_sources()}


@app.post("/imports", response_model=ImportReport, status_code=201)
def create_import(request: ImportRequest) -> ImportReport:
    if request.source not in known_sources():
        raise HTTPException(
            status_code=400,
            detail=(
                f"unknown source {request.source!r}; "
                f"known: {', '.join(known_sources())}"
            ),
        )
    path = Path(request.file_path)
    if not path.is_file():
        raise HTTPException(
            status_code=404,
            detail=f"file not found: {path}",
        )
    try:
        return import_file(db_path(), request.source, path)
    except (ValueError, KeyError, json.JSONDecodeError) as exc:
        raise HTTPException(status_code=422, detail=str(exc)) from exc


@app.get("/imports")
def imports() -> list[dict]:
    return repository.list_import_runs(db_path())


@app.get("/cases")
def cases(
    severity: str | None = None,
    limit: int = Query(default=50, ge=1, le=200),
    offset: int = Query(default=0, ge=0),
) -> dict:
    return {
        "items": repository.list_cases(
            db_path(),
            severity=severity,
            limit=limit,
            offset=offset,
        ),
        "total": repository.count_cases(db_path(), severity=severity),
        "limit": limit,
        "offset": offset,
    }


@app.get("/cases/{case_id}")
def case_detail(case_id: int) -> dict:
    case = repository.get_case(db_path(), case_id)
    if case is None:
        raise HTTPException(status_code=404, detail="case not found")
    return case


@app.get("/advisories/{advisory_id}")
def advisory_detail(advisory_id: int) -> dict:
    advisory = repository.get_advisory(db_path(), advisory_id)
    if advisory is None:
        raise HTTPException(status_code=404, detail="advisory not found")
    return advisory

