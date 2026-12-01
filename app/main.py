"""漏洞分诊工作台 —— 修复时限策略服务入口。"""

from __future__ import annotations

from fastapi import FastAPI

from app.api import cases, exceptions, rules
from app.policy.engine import DEFAULT_FALLBACK_DAYS


def create_app() -> FastAPI:
    app = FastAPI(
        title="漏洞分诊工作台 - 修复时限策略",
        version="0.1.0",
        description=(
            "组合可达性、资产暴露、数据等级与现有例外，按可配置规则计算漏洞修复到期时间，"
            "并返回命中的规则。规则变更只影响新案件与显式重算，不回改历史案件。"
        ),
    )
    app.include_router(rules.router)
    app.include_router(cases.router)
    app.include_router(exceptions.router)

    @app.get("/health", tags=["meta"])
    def health() -> dict:
        return {
            "status": "ok",
            "fallback_deadline_days": DEFAULT_FALLBACK_DAYS,
        }

    return app


app = create_app()
