from __future__ import annotations

from enum import Enum
from pathlib import Path

from fastapi import FastAPI, HTTPException
from pydantic import BaseModel, Field

from .analyzer.models import Verdict
from .analyzer.service import analyze
from .analyzer.storage import TriageStore

app = FastAPI(
    title="漏洞函数可达性分诊工作台",
    description="基于项目入口与源码调用图，对 SBOM 漏洞函数给出可达/不可达/未知三级结论。",
    version="1.0.0",
)

DB_PATH = "triage.db"


class AnalysisRequest(BaseModel):
    source_root: str = Field(..., description="待分析项目源码根目录")
    vulnerability_manifest: str = Field(..., description="漏洞函数清单 JSON 路径")
    entry_manifest: str | None = Field(None, description="可选的显式入口清单 JSON 路径")


class VerdictFilter(str, Enum):
    reachable = Verdict.REACHABLE.value
    unreachable = Verdict.UNREACHABLE.value
    unknown = Verdict.UNKNOWN.value


@app.get("/health")
def health() -> dict:
    return {"status": "ok"}


@app.post("/analyses", status_code=201)
def create_analysis(request: AnalysisRequest) -> dict:
    if not Path(request.source_root).is_dir():
        raise HTTPException(status_code=400, detail="source_root is not a directory")
    if not Path(request.vulnerability_manifest).is_file():
        raise HTTPException(status_code=400, detail="vulnerability_manifest not found")
    try:
        return analyze(
            source_root=request.source_root,
            vulnerability_manifest=request.vulnerability_manifest,
            entry_manifest=request.entry_manifest,
            db_path=DB_PATH,
        )
    except (ValueError, SyntaxError) as exc:
        raise HTTPException(status_code=400, detail=str(exc)) from exc


@app.get("/triage-results")
def list_triage_results(verdict: VerdictFilter | None = None) -> list[dict]:
    with TriageStore(DB_PATH) as store:
        return store.list_results(
            verdict=Verdict(verdict.value) if verdict else None
        )


@app.get("/triage-results/{vuln_id}")
def get_triage_result(vuln_id: str) -> dict:
    with TriageStore(DB_PATH) as store:
        result = store.get_result(vuln_id)
    if result is None:
        raise HTTPException(status_code=404, detail="vulnerability result not found")
    return result
