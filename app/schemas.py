from __future__ import annotations

from datetime import date
from enum import Enum
from typing import Literal

from pydantic import AliasChoices, BaseModel, ConfigDict, Field, field_validator, model_validator

from app.domain import MAPPED_FIELDS


class CaseStatus(str, Enum):
    triaged = "triaged"
    assigned = "assigned"
    in_progress = "in_progress"
    resolved = "resolved"
    closed = "closed"
    false_positive = "false_positive"
    accepted_risk = "accepted_risk"


class CasePatch(BaseModel):
    model_config = ConfigDict(extra="forbid")

    assignee: str | None = Field(default=None, min_length=1, max_length=120)
    due_date: date | None = None
    status: CaseStatus | None = None
    evidence_id: str | None = Field(default=None, min_length=1, max_length=120)

    @model_validator(mode="after")
    def reject_empty_patch(self) -> "CasePatch":
        if not self.model_fields_set:
            raise ValueError("至少需要修改一个字段")
        for field in ("assignee", "status", "evidence_id"):
            if field in self.model_fields_set and getattr(self, field) is None:
                raise ValueError(f"{field} 不能为空")
        return self


class RemoteTicketPatch(BaseModel):
    model_config = ConfigDict(extra="forbid")

    owner: str | None = Field(default=None, min_length=1, max_length=120)
    deadline: date | None = None
    status: CaseStatus | None = None
    evidence_number: str | None = Field(default=None, min_length=1, max_length=120)
    actor: str = Field(default="remote-system", min_length=1, max_length=120)

    @model_validator(mode="after")
    def reject_empty_patch(self) -> "RemoteTicketPatch":
        if not self.model_fields_set - {"actor"}:
            raise ValueError("至少需要修改一个工单字段")
        for field in ("owner", "status", "evidence_number"):
            if field in self.model_fields_set and getattr(self, field) is None:
                raise ValueError(f"{field} 不能为空")
        return self


class ConflictResolve(BaseModel):
    model_config = ConfigDict(extra="forbid")

    strategy: Literal["local", "remote"] | None = None
    values: dict[str, str | None] | None = Field(
        default=None,
        validation_alias=AliasChoices("values", "merged_fields", "fields"),
    )

    @field_validator("values")
    @classmethod
    def validate_fields(cls, value: dict[str, str | None] | None):
        if value is None:
            return value
        unknown = set(value) - set(MAPPED_FIELDS)
        if unknown:
            raise ValueError(f"不支持合并字段: {', '.join(sorted(unknown))}")
        for field in ("assignee", "status", "evidence_id"):
            if field in value and not value[field]:
                raise ValueError(f"{field} 不能为空")
        status = value.get("status")
        if status is not None and status not in CaseStatus._value2member_map_:
            raise ValueError(f"不支持的状态: {status}")
        due_date = value.get("due_date")
        if due_date:
            try:
                date.fromisoformat(due_date)
            except ValueError as exc:
                raise ValueError("due_date 必须是 YYYY-MM-DD") from exc
        return value

    @model_validator(mode="after")
    def require_choice(self) -> "ConflictResolve":
        if self.strategy is None and not self.values:
            raise ValueError("strategy 或 values 至少提供一个")
        return self


class TicketLinkOut(BaseModel):
    ticket_id: str
    remote_revision: int
    last_synced_at: str
    baseline: dict[str, str | None]


class CaseOut(BaseModel):
    id: str
    case_no: str
    title: str
    assignee: str
    due_date: str | None
    status: str
    evidence_id: str
    local_revision: int
    created_at: str
    updated_at: str
    ticket: TicketLinkOut | None = None


class RemoteTicketOut(BaseModel):
    ticket_id: str
    case_no: str | None
    title: str
    owner: str
    deadline: str | None
    status: str
    evidence_number: str
    revision: int
    updated_at: str


class ConflictOut(BaseModel):
    id: int
    case_id: str
    ticket_id: str
    local_snapshot: dict[str, str | None]
    remote_snapshot: dict[str, str | None]
    baseline_snapshot: dict[str, str | None]
    conflicting_fields: list[str]
    status: str
    resolution: dict[str, str | None] | None
    created_at: str
    resolved_at: str | None


class SyncResult(BaseModel):
    case_id: str
    ticket_id: str
    action: Literal[
        "created",
        "linked",
        "pushed",
        "pulled",
        "merged",
        "in_sync",
        "conflict",
        "conflict_open",
    ]
    changed_fields: list[str] = Field(default_factory=list)
    remote_revision: int
    conflict: ConflictOut | None = None


class SyncAllResult(BaseModel):
    results: list[SyncResult]
