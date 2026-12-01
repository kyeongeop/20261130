from __future__ import annotations

from datetime import datetime
from typing import Any

from pydantic import AliasChoices, BaseModel, ConfigDict, Field, field_validator


class PersonIn(BaseModel):
    model_config = ConfigDict(extra="ignore")

    id: str = Field(min_length=1)
    name: str = Field(min_length=1)
    email: str | None = None
    team: str = Field(min_length=1)
    active: bool = True


class RepositoryIn(BaseModel):
    model_config = ConfigDict(extra="ignore")

    name: str = Field(min_length=1)
    owning_team: str | None = Field(
        default=None,
        validation_alias=AliasChoices("owning_team", "team"),
    )
    packages: list[str] = Field(default_factory=list)


class MaintenanceIn(BaseModel):
    model_config = ConfigDict(extra="ignore")

    id: str | None = None
    person_id: str = Field(min_length=1)
    repository: str = Field(min_length=1)
    package: str = Field(min_length=1)
    action: str = "maintenance"
    occurred_at: datetime = Field(
        validation_alias=AliasChoices(
            "occurred_at",
            "maintained_at",
            "timestamp",
        )
    )

    @field_validator("action")
    @classmethod
    def normalize_action(cls, value: str) -> str:
        return value.strip().lower() or "maintenance"


class CaseIn(BaseModel):
    model_config = ConfigDict(extra="ignore")

    id: str = Field(min_length=1, validation_alias=AliasChoices("id", "case_id"))
    title: str = ""
    package: str = Field(min_length=1)
    repository: str = Field(
        min_length=1,
        validation_alias=AliasChoices("repository", "repo"),
    )
    owning_team: str | None = Field(
        default=None,
        validation_alias=AliasChoices("owning_team", "team"),
    )
    status: str = "open"
    assignee_id: str | None = Field(
        default=None,
        validation_alias=AliasChoices("assignee_id", "assignee"),
    )


class ImportPayload(BaseModel):
    model_config = ConfigDict(extra="ignore")

    people: list[PersonIn] = Field(default_factory=list)
    repositories: list[RepositoryIn] = Field(default_factory=list)
    maintenance: list[MaintenanceIn] = Field(default_factory=list)
    maintenance_records: list[MaintenanceIn] = Field(default_factory=list)
    cases: list[CaseIn] = Field(default_factory=list)

    def all_maintenance(self) -> list[MaintenanceIn]:
        seen: set[tuple[Any, ...]] = set()
        records: list[MaintenanceIn] = []
        for record in [*self.maintenance, *self.maintenance_records]:
            key = (
                record.person_id,
                record.repository,
                record.package,
                record.action,
                record.occurred_at,
            )
            if key not in seen:
                seen.add(key)
                records.append(record)
        return records


class AssignmentOverrideIn(BaseModel):
    model_config = ConfigDict(extra="ignore")

    assignee_id: str | None = Field(
        default=None,
        validation_alias=AliasChoices("assignee_id", "person_id", "assignee"),
    )
    reason: str | None = None
    overridden_by: str = "human"


class CandidateOut(BaseModel):
    assignee_id: str
    assignee_name: str
    team: str
    score: float
    reasons: list[str]


class ManualOverrideOut(BaseModel):
    assignee_id: str
    assignee_name: str
    reason: str | None
    overridden_by: str | None
    updated_at: datetime


class CaseOut(BaseModel):
    id: str
    title: str
    package: str
    repository: str
    owning_team: str
    status: str
    assignee_id: str | None
    assignee_name: str | None
    assignment_source: str
    imported_assignee_id: str | None
    suggested_assignee_id: str | None
    suggested_assignee_name: str | None
    manual_override: ManualOverrideOut | None


class SuggestionOut(BaseModel):
    case_id: str
    suggested_assignee: CandidateOut | None
    alternatives: list[CandidateOut]
    manual_override: ManualOverrideOut | None
    effective_assignee_id: str | None
    assignment_source: str
    generated_at: datetime
    assignee_id: str | None
    assignee_name: str | None
    reasons: list[str]


class ImportResultOut(BaseModel):
    people_upserted: int
    repositories_upserted: int
    maintenance_records_upserted: int
    cases_upserted: int
    manual_overrides_preserved: int
    case_ids: list[str]

