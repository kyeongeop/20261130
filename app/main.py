from __future__ import annotations

import asyncio
import logging
from collections.abc import AsyncIterator, Callable
from contextlib import asynccontextmanager, suppress
from datetime import datetime

from fastapi import FastAPI, Request
from fastapi.responses import JSONResponse

from app.api import router
from app.config import Settings
from app.db import Database
from app.errors import DomainError
from app.schemas import HealthOut
from app.service import TriageService
from app.timeutils import utcnow

logger = logging.getLogger(__name__)


async def _scheduler_loop(service: TriageService, interval: float) -> None:
    while True:
        await asyncio.sleep(interval)
        try:
            await asyncio.to_thread(service.sweep)
        except Exception:
            logger.exception("expiry sweep failed")


def create_app(
    settings: Settings | None = None,
    clock: Callable[[], datetime] = utcnow,
) -> FastAPI:
    active_settings = settings or Settings.from_env()
    service = TriageService(
        Database(active_settings.database_path),
        active_settings,
        clock,
    )

    @asynccontextmanager
    async def lifespan(_: FastAPI) -> AsyncIterator[None]:
        service.initialize()
        try:
            service.sweep()
        except Exception:
            logger.exception("initial expiry sweep failed")
        scheduler: asyncio.Task[None] | None = None
        if active_settings.scheduler_enabled:
            scheduler = asyncio.create_task(
                _scheduler_loop(
                    service, active_settings.scheduler_interval_seconds
                )
            )
        try:
            yield
        finally:
            if scheduler is not None:
                scheduler.cancel()
                with suppress(asyncio.CancelledError):
                    await scheduler

    application = FastAPI(
        title="Vulnerability Triage Workbench",
        description=(
            "Evidence-backed, expiring false-positive exceptions with "
            "maintainer approval and automatic invalidation."
        ),
        version="0.1.0",
        lifespan=lifespan,
    )
    application.state.service = service
    application.state.settings = active_settings
    application.include_router(router)

    @application.exception_handler(DomainError)
    async def handle_domain_error(
        _: Request, exc: DomainError
    ) -> JSONResponse:
        content: dict = {"detail": exc.detail}
        if exc.code:
            content["code"] = exc.code
        if exc.context:
            content["context"] = exc.context
        return JSONResponse(status_code=exc.status_code, content=content)

    @application.get("/healthz", response_model=HealthOut)
    def health() -> dict:
        return {
            "status": "ok",
            "database": str(active_settings.database_path),
        }

    return application


app = create_app()

