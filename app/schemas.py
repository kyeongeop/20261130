from __future__ import annotations

from datetime import datetime
from typing import Literal

from pydantic import BaseModel, ConfigDict, Field


class StrictModel(BaseModel):
    model_config = ConfigDict(extra="forbid")


class FindingCreate(StrictModel):
    id: str | None = Field(default=None, min_length=1, max_length=120)
    vulnerability_id: str = Field(min_length=1, max_length=200)
    package_name: str = Field(min_length=1, max_length=200)
    package_version: str = Field(min_length=1, max_length=100)
    reachable: bool
    deployment_scope: str = Field(min_length=1, max_length=200)


class FindingUpdate(StrictModel):
    package_version: str | None = Field(default=None, min_length=1, max_length=100)
    reachable: bool | None = None
    deployment_scope: str | None = Field(default=None, min_length=1, max_length=200)


class FindingOut(BaseModel):
    id: str
    vulnerability_id: str
    package_name: str
    package_version: str
    reachable: bool
    deployment_scope: str
    false_positive: bool
    active_exception_id: str | None
    invalidated_exception_ids: list[str] = Field(default_factory=list)
    created_at: datetime
    updated_at: datetime


class MaintainerCreate(StrictModel):
    maintainer_id: str = Field(min_length=1, max_length=120)


class MaintainerOut(BaseModel):
    package_name: str
    maintainer_id: str
    created_at: datetime


class EvidenceItem(StrictModel):
    kind: Literal[
        "advisory",
        "code_reference",
        "test",
        "runtime",
        "configuration",
        "other",
    ]
    description: str = Field(min_length=1, max_length=4000)
    reference: str | None = Field(default=None, max_length=2000)


class ExceptionConditions(BaseModel):
    reachable: bool
    package_version: str
    deployment_scope: str


class ConditionChange(BaseModel):
    field: Literal["reachable", "package_version", "deployment_scope"]
    expected: bool | str
    actual: bool | str


class FalsePositiveExceptionCreate(StrictModel):
    finding_id: str = Field(min_length=1, max_length=120)
    justification: str = Field(min_length=1, max_length=4000)
    evidence: list[EvidenceItem] = Field(min_length=1, max_length=50)
    expires_at: datetime
    requested_by: str = Field(min_length=1, max_length=120)
    review_assignee: str | None = Field(default=None, max_length=120)


class ApprovalRequest(StrictModel):
    approved_by: str = Field(min_length=1, max_length=120)
    note: str | None = Field(default=None, max_length=4000)


class RejectionRequest(StrictModel):
    rejected_by: str = Field(min_length=1, max_length=120)
    note: str = Field(min_length=1, max_length=4000)


class FalsePositiveExceptionOut(BaseModel):
    id: str
    finding_id: str
    status: Literal["pending", "approved", "rejected", "expired", "invalidated"]
    justification: str
    evidence: list[EvidenceItem]
    conditions: ExceptionConditions
    expires_at: datetime
    requested_by: str
    requested_at: datetime
    approved_by: str | None
    approved_at: datetime | None
    rejected_by: str | None
    rejected_at: datetime | None
    decision_note: str | None
    expired_at: datetime | None
    invalidated_at: datetime | None
    invalidated_reason: str | None
    invalidation_details: list[ConditionChange] = Field(default_factory=list)
    created_at: datetime
    updated_at: datetime


class ReviewTaskOut(BaseModel):
    id: str
    exception_id: str
    finding_id: str
    reason: Literal["expiring_soon", "expired"]
    status: Literal["open", "completed", "cancelled"]
    assigned_to: str | None
    due_at: datetime
    created_at: datetime
    completed_at: datetime | None
    completed_by: str | None
    completion_note: str | None
    cancelled_at: datetime | None
    cancellation_reason: str | None


class CompleteReviewTaskRequest(StrictModel):
    completed_by: str = Field(min_length=1, max_length=120)
    note: str | None = Field(default=None, max_length=4000)


class ExceptionEventOut(BaseModel):
    id: int
    exception_id: str
    event_type: str
    actor: str | None
    details: dict | list | None
    created_at: datetime


class SweepResult(BaseModel):
    evaluated_at: datetime
    expired_exception_ids: list[str]
    review_task_ids_created: list[str]


class HealthOut(BaseModel):
    status: Literal["ok"]
    database: str
