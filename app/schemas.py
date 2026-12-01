from __future__ import annotations

from typing import Literal

from pydantic import BaseModel, ConfigDict, Field, field_validator


class InputModel(BaseModel):
    model_config = ConfigDict(str_strip_whitespace=True)


class EvidenceCreate(InputModel):
    kind: str = Field(default="link", min_length=1, max_length=32)
    label: str = Field(min_length=1, max_length=200)
    url: str = Field(default="", max_length=1000)
    excerpt: str = Field(default="", max_length=5000)


class SourceRecordCreate(InputModel):
    source: str = Field(min_length=1, max_length=80)
    external_id: str = Field(min_length=1, max_length=200)
    title: str = Field(default="", max_length=500)
    description: str = Field(default="", max_length=20000)
    url: str = Field(default="", max_length=1000)
    published_at: str | None = None
    aliases: list[str] = Field(default_factory=list)
    evidence: list[EvidenceCreate] = Field(default_factory=list)

    @field_validator("source", "external_id")
    @classmethod
    def non_blank(cls, value: str) -> str:
        value = value.strip()
        if not value:
            raise ValueError("must not be blank")
        return value


class CaseCreate(InputModel):
    title: str = Field(min_length=1, max_length=500)
    summary: str = Field(default="", max_length=10000)
    status: str = Field(default="open", max_length=32)
    assignee: str | None = Field(default=None, max_length=100)
    source_record: SourceRecordCreate


class AliasCreate(InputModel):
    alias: str = Field(min_length=1, max_length=200)


class CommentCreate(InputModel):
    author: str = Field(min_length=1, max_length=100)
    body: str = Field(min_length=1, max_length=10000)


class AssignRequest(InputModel):
    assignee: str = Field(min_length=1, max_length=100)
    assigned_by: str = Field(min_length=1, max_length=100)


class MergeRequest(InputModel):
    primary_case_id: int = Field(gt=0)
    merged_case_ids: list[int] = Field(min_length=1)
    confirmed_by: str = Field(min_length=1, max_length=100)
    confirm: bool = False
    note: str = Field(default="", max_length=2000)

    @field_validator("merged_case_ids")
    @classmethod
    def unique_ids(cls, value: list[int]) -> list[int]:
        if len(set(value)) != len(value):
            raise ValueError("merged_case_ids must be unique")
        return value


class ConfirmSuggestionRequest(InputModel):
    confirmed_by: str = Field(min_length=1, max_length=100)
    confirm: bool = False
    primary_case_id: int | None = Field(default=None, gt=0)
    note: str = Field(default="", max_length=2000)


class RejectSuggestionRequest(InputModel):
    decided_by: str = Field(min_length=1, max_length=100)
    note: str = Field(default="", max_length=2000)


class SplitRequest(InputModel):
    case_ids: list[int] = Field(min_length=1)
    confirmed_by: str = Field(min_length=1, max_length=100)
    confirm: bool = False
    note: str = Field(default="", max_length=2000)

    @field_validator("case_ids")
    @classmethod
    def unique_ids(cls, value: list[int]) -> list[int]:
        if len(set(value)) != len(value):
            raise ValueError("case_ids must be unique")
        return value


class UndoMergeRequest(InputModel):
    case_ids: list[int] = Field(default_factory=list)
    confirmed_by: str = Field(min_length=1, max_length=100)
    confirm: bool = False
    note: str = Field(default="", max_length=2000)


class CaseStatusRequest(InputModel):
    status: Literal["open", "triage", "resolved", "closed"]
