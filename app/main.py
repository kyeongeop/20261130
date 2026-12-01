from __future__ import annotations

from contextlib import asynccontextmanager
from typing import Annotated

from fastapi import APIRouter, Depends, FastAPI, Query, Request, Response
from fastapi.responses import JSONResponse

from app import __version__
from app.config import Settings
from app.database import Database
from app.repository import VerificationRepository
from app.schemas import (
    ConfirmationCreate,
    PackageList,
    PackageView,
    VerificationCreate,
    VerificationList,
    VerificationStatus,
    VerificationView,
)
from app.service import ServiceError, VerificationService


def _service(request: Request) -> VerificationService:
    return request.app.state.service


ServiceDep = Annotated[VerificationService, Depends(_service)]


verification_router = APIRouter()
package_router = APIRouter()


@verification_router.post("", response_model=VerificationView, status_code=201)
def create_verification(
    payload: VerificationCreate,
    service: ServiceDep,
) -> VerificationView:
    return service.create(payload)


@verification_router.get("", response_model=VerificationList)
def list_verifications(
    service: ServiceDep,
    vulnerability_id: str | None = None,
    package_name: str | None = None,
    status: VerificationStatus | None = None,
    limit: Annotated[int, Query(ge=1, le=200)] = 50,
    offset: Annotated[int, Query(ge=0)] = 0,
) -> VerificationList:
    return service.list(
        vulnerability_id=vulnerability_id,
        package_name=package_name,
        status=status,
        limit=limit,
        offset=offset,
    )


@verification_router.get("/{verification_id}", response_model=VerificationView)
def get_verification(verification_id: str, service: ServiceDep) -> VerificationView:
    return service.get(verification_id)


@verification_router.post(
    "/{verification_id}/evaluate",
    response_model=VerificationView,
)
def evaluate_verification(verification_id: str, service: ServiceDep) -> VerificationView:
    return service.evaluate(verification_id)


@verification_router.post(
    "/{verification_id}/confirm",
    response_model=VerificationView,
)
def confirm_verification(
    verification_id: str,
    payload: ConfirmationCreate,
    service: ServiceDep,
) -> VerificationView:
    return service.confirm(verification_id, payload)


@verification_router.post(
    "/{verification_id}/packages",
    response_model=PackageView,
    status_code=201,
)
def create_package(verification_id: str, service: ServiceDep) -> PackageView:
    return service.create_package(verification_id)


@verification_router.get(
    "/{verification_id}/packages",
    response_model=PackageList,
)
def list_packages(verification_id: str, service: ServiceDep) -> PackageList:
    return service.list_packages(verification_id)


@package_router.get("/{package_id}", response_model=PackageView)
def get_package(package_id: str, service: ServiceDep) -> PackageView:
    package = service.get_package(package_id)
    return service.package_view(package)


@package_router.get("/{package_id}/download")
def download_package(package_id: str, service: ServiceDep) -> Response:
    package = service.get_package(package_id)
    return Response(
        content=package.content,
        media_type="application/zip",
        headers={
            "Content-Disposition": f'attachment; filename="{package.filename}"',
            "Content-Length": str(package.size_bytes),
            "X-Checksum-Sha256": package.sha256,
        },
    )


def create_app(settings: Settings | None = None) -> FastAPI:
    resolved_settings = settings or Settings.from_env()
    database = Database(resolved_settings.database_path)
    service = VerificationService(
        repository=VerificationRepository(database),
        settings=resolved_settings,
    )

    @asynccontextmanager
    async def lifespan(application: FastAPI):
        database.initialize()
        application.state.service = service
        yield

    application = FastAPI(
        title="Patch Existence Verifier",
        version=__version__,
        description=(
            "Patch existence verification for vulnerability triage. "
            "Supports version, source-code, and binary features."
        ),
        lifespan=lifespan,
    )
    application.state.settings = resolved_settings
    application.state.database = database
    application.state.service = service

    @application.exception_handler(ServiceError)
    async def service_error_handler(_request: Request, exc: ServiceError) -> JSONResponse:
        return JSONResponse(status_code=exc.status_code, content={"detail": str(exc)})

    @application.get("/", include_in_schema=False)
    def index() -> dict[str, str]:
        return {
            "service": "patch-existence-verifier",
            "version": __version__,
            "docs": "/docs",
            "health": "/healthz",
        }

    @application.get("/healthz", include_in_schema=False)
    def health() -> dict[str, str]:
        return {"status": "ok"}

    application.include_router(verification_router, prefix="/api/v1/verifications")
    application.include_router(
        verification_router,
        prefix="/api/v1/patch-verifications",
        include_in_schema=False,
    )
    application.include_router(package_router, prefix="/api/v1/packages")
    return application


app = create_app()


def run() -> None:
    import os

    import uvicorn

    uvicorn.run(
        "app.main:app",
        host=os.environ.get("PATCH_VERIFY_HOST", "127.0.0.1"),
        port=int(os.environ.get("PATCH_VERIFY_PORT", "8000")),
        reload=False,
    )

