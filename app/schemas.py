"""Pydantic 请求/响应模型."""

from __future__ import annotations

from typing import Literal

from pydantic import BaseModel, Field, model_validator

Severity = Literal["critical", "high", "medium", "low"]
ExceptionStatus = Literal["none", "pending", "approved", "rejected"]


class CaseFilter(BaseModel):
    """批量分诊筛选条件:按产品、包、严重度组合过滤."""

    product: str | None = None
    package: str | None = None
    severities: list[Severity] | None = None


class BulkChanges(BaseModel):
    """要批量写入的字段,至少指定一项."""

    assignee: str | None = None
    exception_status: ExceptionStatus | None = None

    @model_validator(mode="after")
    def at_least_one_field(self) -> "BulkChanges":
        if self.assignee is None and self.exception_status is None:
            raise ValueError("assignee 与 exception_status 至少指定一项")
        return self


class PreviewRequest(BaseModel):
    filter: CaseFilter = Field(default_factory=CaseFilter)
    changes: BulkChanges
    only_unassigned: bool = False


class FieldChange(BaseModel):
    case_id: str
    field: str
    old: str | None
    new: str | None


class Conflict(BaseModel):
    case_id: str
    reason: str


class PreviewResponse(BaseModel):
    matched_count: int
    change_count: int
    changes: list[FieldChange]
    conflicts: list[Conflict]
    unchanged: list[str]
    case_versions: dict[str, int]


class CommitRequest(BaseModel):
    filter: CaseFilter = Field(default_factory=CaseFilter)
    changes: BulkChanges
    only_unassigned: bool = False
    expected_versions: dict[str, int] = Field(default_factory=dict)


class CommitFailure(BaseModel):
    case_id: str
    reason: str


class CommitResponse(BaseModel):
    batch_id: int
    applied: list[str]
    failed: list[CommitFailure]


class UndoFailure(BaseModel):
    case_id: str
    reason: str


class UndoResponse(BaseModel):
    batch_id: int
    status: str
    restored: list[str]
    failed: list[UndoFailure]


class BatchItemOut(BaseModel):
    case_id: str
    field: str
    old_value: str | None
    new_value: str | None
    status: str


class BatchOut(BaseModel):
    id: int
    created_at: str
    action: str
    status: str
    items: list[BatchItemOut]
