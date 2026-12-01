"""例外管理路由。

新增/过期例外不会自动改写到期时间，需要显式调用重算接口，
保证“规则修改只影响新案件或明确的批量重算”这一语义。
"""

from __future__ import annotations

from fastapi import APIRouter, Depends, HTTPException, status

from app.dependencies import get_conn
from app.policy.models import ExceptionCreate, ExceptionOut
from app.policy.repository import NotFoundError, add_exception, list_exceptions
from app.policy.serializers import exception_out

router = APIRouter(tags=["exceptions"])


@router.get(
    "/cases/{case_id}/exceptions",
    response_model=list[ExceptionOut],
    summary="查看案件的全部例外记录",
)
def index(case_id: int, conn=Depends(get_conn)) -> list[ExceptionOut]:
    try:
        return [exception_out(row) for row in list_exceptions(conn, case_id)]
    except NotFoundError as exc:
        raise HTTPException(status_code=404, detail=str(exc)) from exc


@router.post(
    "/exceptions",
    response_model=ExceptionOut,
    status_code=status.HTTP_201_CREATED,
    summary="登记例外（延长天数与可选过期时间），需重算后才影响到期时间",
)
def create(payload: ExceptionCreate, conn=Depends(get_conn)) -> ExceptionOut:
    try:
        return exception_out(add_exception(conn, payload))
    except NotFoundError as exc:
        raise HTTPException(status_code=404, detail=str(exc)) from exc
