"""修复时限规则管理路由。"""

from __future__ import annotations

from fastapi import APIRouter, Depends, HTTPException, Response, status

from app.dependencies import get_conn
from app.policy.models import RuleCreate, RuleOut, RuleUpdate
from app.policy.repository import (
    ConflictError,
    NotFoundError,
    create_rule,
    delete_rule,
    get_policy_version,
    get_rule,
    list_rules,
    update_rule,
)
from app.policy.serializers import rule_out

router = APIRouter(prefix="/rules", tags=["rules"])


@router.get("", response_model=list[RuleOut], summary="列出全部规则（按优先级）")
def index(conn=Depends(get_conn)) -> list[RuleOut]:
    return [rule_out(row) for row in list_rules(conn)]


@router.post(
    "",
    response_model=RuleOut,
    status_code=status.HTTP_201_CREATED,
    summary="新建规则（只影响之后创建/重算的案件）",
)
def create(payload: RuleCreate, conn=Depends(get_conn)) -> RuleOut:
    return rule_out(create_rule(conn, payload))


@router.get("/policy-version", summary="当前策略版本号")
def policy_version(conn=Depends(get_conn)) -> dict:
    return {"policy_version": get_policy_version(conn)}


@router.get("/{rule_id}", response_model=RuleOut, summary="查看单条规则")
def show(rule_id: int, conn=Depends(get_conn)) -> RuleOut:
    try:
        return rule_out(get_rule(conn, rule_id))
    except NotFoundError as exc:
        raise HTTPException(status_code=404, detail=str(exc)) from exc


@router.patch("/{rule_id}", response_model=RuleOut, summary="修改规则并生成新版本")
def update(rule_id: int, payload: RuleUpdate, conn=Depends(get_conn)) -> RuleOut:
    try:
        return rule_out(update_rule(conn, rule_id, payload))
    except NotFoundError as exc:
        raise HTTPException(status_code=404, detail=str(exc)) from exc


@router.delete(
    "/{rule_id}",
    status_code=status.HTTP_204_NO_CONTENT,
    summary="删除未被案件快照引用的规则",
)
def remove(rule_id: int, conn=Depends(get_conn)) -> Response:
    try:
        delete_rule(conn, rule_id)
    except NotFoundError as exc:
        raise HTTPException(status_code=404, detail=str(exc)) from exc
    except ConflictError as exc:
        raise HTTPException(status_code=409, detail=str(exc)) from exc
    return Response(status_code=status.HTTP_204_NO_CONTENT)
