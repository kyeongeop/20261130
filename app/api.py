from __future__ import annotations

from datetime import datetime
from typing import Annotated, Literal

from fastapi import APIRouter, Depends, Query, Request, status

from app.schemas import (
    ApprovalRequest,
    CompleteReviewTaskRequest,
    ExceptionEventOut,
    FalsePositiveExceptionCreate,
    FalsePositiveExceptionOut,
    FindingCreate,
    FindingOut,
    FindingUpdate,
    MaintainerCreate,
    MaintainerOut,
    RejectionRequest,
    ReviewTaskOut,
    SweepResult,
)
from app.service import TriageService

router = APIRouter(prefix="/api")

ExceptionStatus = Literal["pending", "approved", "rejected", "expired", "invalidated"]
TaskStatus = Literal["open", "completed", "cancelled"]


def get_service(request: Request) -> TriageService:
    return request.app.state.service


ServiceDep = Annotated[TriageService, Depends(get_service)]


@router.post(
    "/findings",
    response_model=FindingOut,
    status_code=status.HTTP_201_CREATED,
)
def create_finding(payload: FindingCreate, service: ServiceDep) -> dict:
    return service.create_finding(payload)


@router.get("/findings", response_model=list[FindingOut])
def list_findings(service: ServiceDep) -> list[dict]:
    return service.list_findings()


@router.get("/findings/{finding_id}", response_model=FindingOut)
def get_finding(finding_id: str, service: ServiceDep) -> dict:
    return service.get_finding(finding_id)


@router.patch("/findings/{finding_id}", response_model=FindingOut)
def update_finding(
    finding_id: str, payload: FindingUpdate, service: ServiceDep
) -> dict:
    return service.update_finding(finding_id, payload)


@router.post(
    "/packages/{package_name}/maintainers",
    response_model=MaintainerOut,
    status_code=status.HTTP_201_CREATED,
)
def add_maintainer(
    package_name: str, payload: MaintainerCreate, service: ServiceDep
) -> dict:
    return service.add_maintainer(package_name, payload.maintainer_id)


@router.get(
    "/packages/{package_name}/maintainers",
    response_model=list[MaintainerOut],
)
def list_maintainers(package_name: str, service: ServiceDep) -> list[dict]:
    return service.list_maintainers(package_name)


@router.post(
    "/false-positive-exceptions",
    response_model=FalsePositiveExceptionOut,
    status_code=status.HTTP_201_CREATED,
)
def create_exception(
    payload: FalsePositiveExceptionCreate, service: ServiceDep
) -> dict:
    return service.create_exception(payload)


@router.get(
    "/false-positive-exceptions",
    response_model=list[FalsePositiveExceptionOut],
)
def list_exceptions(
    service: ServiceDep,
    exception_status: Annotated[ExceptionStatus | None, Query(alias="status")] = None,
    finding_id: str | None = None,
    package_name: str | None = None,
) -> list[dict]:
    return service.list_exceptions(
        status=exception_status,
        finding_id=finding_id,
        package_name=package_name,
    )


@router.get(
    "/false-positive-exceptions/{exception_id}",
    response_model=FalsePositiveExceptionOut,
)
def get_exception(exception_id: str, service: ServiceDep) -> dict:
    return service.get_exception(exception_id)


@router.post(
    "/false-positive-exceptions/{exception_id}/approve",
    response_model=FalsePositiveExceptionOut,
)
def approve_exception(
    exception_id: str, payload: ApprovalRequest, service: ServiceDep
) -> dict:
    return service.approve_exception(exception_id, payload.approved_by, payload.note)


@router.post(
    "/false-positive-exceptions/{exception_id}/reject",
    response_model=FalsePositiveExceptionOut,
)
def reject_exception(
    exception_id: str, payload: RejectionRequest, service: ServiceDep
) -> dict:
    return service.reject_exception(exception_id, payload.rejected_by, payload.note)


@router.get(
    "/false-positive-exceptions/{exception_id}/events",
    response_model=list[ExceptionEventOut],
)
def get_exception_events(exception_id: str, service: ServiceDep) -> list[dict]:
    return service.get_events(exception_id)


@router.get("/review-tasks", response_model=list[ReviewTaskOut])
def list_review_tasks(
    service: ServiceDep,
    task_status: Annotated[TaskStatus | None, Query(alias="status")] = None,
    exception_id: str | None = None,
    due_before: datetime | None = None,
) -> list[dict]:
    return service.list_review_tasks(
        status=task_status,
        exception_id=exception_id,
        due_before=due_before,
    )


@router.post(
    "/review-tasks/{task_id}/complete",
    response_model=ReviewTaskOut,
)
def complete_review_task(
    task_id: str, payload: CompleteReviewTaskRequest, service: ServiceDep
) -> dict:
    return service.complete_review_task(task_id, payload.completed_by, payload.note)


@router.post("/maintenance/expiry-sweep", response_model=SweepResult)
def expiry_sweep(service: ServiceDep) -> dict:
    return service.sweep()
