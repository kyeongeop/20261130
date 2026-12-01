"""FastAPI 入口:漏洞分诊工作台 - 批量分诊预览."""

from __future__ import annotations

import sqlite3
from collections.abc import Iterator
from pathlib import Path

from fastapi import Depends, FastAPI, HTTPException

from . import service
from .db import DEFAULT_DB_PATH, connect, init_db, seed_demo_data
from .schemas import (
    BatchOut,
    CommitRequest,
    CommitResponse,
    PreviewRequest,
    PreviewResponse,
    UndoResponse,
)


def create_app(db_path: str | Path = DEFAULT_DB_PATH, seed: bool = True) -> FastAPI:
    app = FastAPI(title="漏洞分诊工作台", version="1.0.0")
    app.state.db_path = db_path

    conn = connect(db_path)
    init_db(conn)
    if seed:
        seed_demo_data(conn)
    conn.close()

    def get_conn() -> Iterator[sqlite3.Connection]:
        connection = connect(app.state.db_path)
        try:
            yield connection
        finally:
            connection.close()

    @app.get("/cases")
    def list_cases(
        product: str | None = None,
        package: str | None = None,
        conn: sqlite3.Connection = Depends(get_conn),
    ) -> list[dict]:
        sql = "SELECT * FROM cases WHERE 1=1"
        params: list[object] = []
        if product:
            sql += " AND product = ?"
            params.append(product)
        if package:
            sql += " AND package = ?"
            params.append(package)
        return [dict(row) for row in conn.execute(sql + " ORDER BY id", params)]

    @app.post("/bulk-triage/preview", response_model=PreviewResponse)
    def preview(
        req: PreviewRequest, conn: sqlite3.Connection = Depends(get_conn)
    ) -> PreviewResponse:
        return service.build_preview(conn, req)

    @app.post("/bulk-triage/commit", response_model=CommitResponse)
    def commit(
        req: CommitRequest, conn: sqlite3.Connection = Depends(get_conn)
    ) -> CommitResponse:
        return service.commit_bulk_triage(conn, req)

    @app.get("/batches")
    def batches(conn: sqlite3.Connection = Depends(get_conn)) -> list[dict]:
        return service.list_batches(conn)

    @app.get("/batches/{batch_id}", response_model=BatchOut)
    def batch_detail(
        batch_id: int, conn: sqlite3.Connection = Depends(get_conn)
    ) -> dict:
        batch = service.get_batch(conn, batch_id)
        if batch is None:
            raise HTTPException(status_code=404, detail="批次不存在")
        return batch

    @app.post("/batches/{batch_id}/undo", response_model=UndoResponse)
    def undo(
        batch_id: int, conn: sqlite3.Connection = Depends(get_conn)
    ) -> UndoResponse:
        result = service.undo_batch(conn, batch_id)
        if result is None:
            raise HTTPException(status_code=404, detail="批次不存在")
        return result

    return app


app = create_app()
