"""漏洞案件路由：创建即计算期限，并支持显式重算。"""

from __future__ import annotations

from fastapi import APIRouter, Depends, HTTPException, status

from app.dependencies import get_conn
from app.policy.engine import compute_due_at
from app.policy.models import CaseCreate, CaseOut, EvaluationOut, RecalcResult
from app.policy.repository import (
    NotFoundError,
    create_case,
    evaluate,
    get_case,
    list_cases,
    recalculate_all,
    recalculate_case,
)
from app.policy.serializers import case_out
from app.policy.timeutil import utcnow

router = APIRouter(tags=["cases"])


@router.get("/cases", response_model=list[CaseOut], summary="案件列表")
def index(conn=Depends(get_conn)) -> list[CaseOut]:
    return [case_out(row) for row in list_cases(conn)]


@router.post(
    "/cases",
    response_model=CaseOut,
    status_code=status.HTTP_201_CREATED,
    summary="创建案件并立即按当前策略计算到期时间",
)
def create(payload: CaseCreate, conn=Depends(get_conn)) -> CaseOut:
    return case_out(create_case(conn, payload))


@router.get("/cases/{case_id}", response_model=CaseOut, summary="案件详情（含命中规则）")
def show(case_id: int, conn=Depends(get_conn)) -> CaseOut:
    try:
        return case_out(get_case(conn, case_id))
    except NotFoundError as exc:
        raise HTTPException(status_code=404, detail=str(exc)) from exc


@router.post(
    "/cases/{case_id}/recalculate",
    response_model=CaseOut,
    summary="显式重算单个案件（规则修改后不会自动触发）",
)
def recalc_one(case_id: int, conn=Depends(get_conn)) -> CaseOut:
    try:
        row, _ = recalculate_case(conn, case_id)
    except NotFoundError as exc:
        raise HTTPException(status_code=404, detail=str(exc)) from exc
    return case_out(row)


@router.post(
    "/recalculations",
    response_model=RecalcResult,
    summary="显式批量重算全部案件",
)
def recalc_batch(conn=Depends(get_conn)) -> RecalcResult:
    result = recalculate_all(conn)
    return RecalcResult(
        recalculated=result["recalculated"],
        changed=result["changed"],
        policy_version_before=result["policy_version_before"],
        policy_version_after=result["policy_version_after"],
        cases=[case_out(row) for row in result["rows"]],
    )


class EvaluationRequest(CaseCreate):
    """试算请求：复用案件字段，discovered_at 缺省取当前时间。"""


@router.post(
    "/evaluations",
    response_model=EvaluationOut,
    summary="按给定事实试算命中规则与到期时间，不落库",
)
def preview(payload: EvaluationRequest, conn=Depends(get_conn)) -> EvaluationOut:
    discovered = payload.discovered_at or utcnow()
    result = evaluate(
        conn,
        reachability=payload.reachability,
        exposure=payload.exposure,
        data_level=payload.data_level,
        has_active_exception=False,
    )
    match = result["match"]
    rule = match.rule
    due_at = compute_due_at(discovered, result["base_deadline_days"], 0)
    return EvaluationOut(
        reachability=payload.reachability,
        exposure=payload.exposure,
        data_level=payload.data_level,
        has_active_exception=False,
        matched_rule_id=rule.id if rule else None,
        matched_rule_name=rule.name if rule else None,
        matched_rule_version=rule.version if rule else None,
        matched=match.matched,
        fallback_used=match.fallback_used,
        base_deadline_days=result["base_deadline_days"],
        extension_days=0,
        total_deadline_days=result["base_deadline_days"],
        due_at=due_at,
    )
