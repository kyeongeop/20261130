from __future__ import annotations

import re
from enum import StrEnum
from typing import Literal

from pydantic import BaseModel, ConfigDict, Field, field_validator, model_validator


class Conclusion(StrEnum):
    PATCHED = "patched"
    UNPATCHED = "unpatched"
    UNKNOWN = "unknown"


class Signal(StrEnum):
    PATCHED = "patched"
    VULNERABLE = "vulnerable"


class VerificationStatus(StrEnum):
    PENDING = "pending"
    ASSESSED = "assessed"
    CONFIRMED = "confirmed"


class VersionFeature(BaseModel):
    model_config = ConfigDict(extra="forbid")

    id: str = ""
    kind: Literal["compare", "regex", "exact"] = "compare"
    signal: Signal = Signal.PATCHED
    operator: Literal[">", ">=", "<", "<=", "==", "!="] = ">="
    value: str | None = None
    pattern: str | None = None
    comparator: Literal["auto", "debian", "rpm", "semver", "generic"] = "auto"
    description: str | None = None

    @field_validator("id", "value", "description")
    @classmethod
    def strip_optional_text(cls, value: str | None) -> str | None:
        if value is None:
            return None
        value = value.strip()
        return value or None

    @model_validator(mode="after")
    def validate_required_fields(self) -> VersionFeature:
        if self.kind in {"compare", "exact"} and not self.value:
            raise ValueError(f"{self.kind} version feature requires value")
        if self.kind == "regex":
            if not self.pattern:
                raise ValueError("regex version feature requires pattern")
            try:
                re.compile(self.pattern)
            except re.error as exc:
                raise ValueError(f"invalid version regular expression: {exc}") from exc
        return self


class ArtifactFeature(BaseModel):
    model_config = ConfigDict(extra="forbid")

    id: str = ""
    kind: Literal["text", "binary", "sha256"] = "text"
    path: str
    signal: Signal = Signal.PATCHED
    match_mode: Literal["contains", "regex", "exact"] = "contains"
    pattern: str | None = None
    encoding: Literal["utf-8", "latin-1", "hex"] = "utf-8"
    case_sensitive: bool = True
    when_missing: Literal["unknown", "patched", "unpatched"] = "unknown"
    max_bytes: int | None = Field(default=None, ge=1)
    description: str | None = None

    @field_validator("id", "path", "description")
    @classmethod
    def strip_required_text(cls, value: str | None) -> str | None:
        if value is None:
            return None
        value = value.strip()
        return value or None

    @field_validator("path")
    @classmethod
    def require_path(cls, value: str | None) -> str:
        if not value:
            raise ValueError("artifact path must not be empty")
        return value

    @model_validator(mode="after")
    def validate_pattern(self) -> ArtifactFeature:
        if self.pattern is None or not self.pattern:
            raise ValueError("artifact feature requires pattern")
        if self.kind == "sha256":
            self.pattern = self.pattern.strip()
            if not re.fullmatch(r"[0-9a-fA-F]{64}", self.pattern):
                raise ValueError("sha256 pattern must be a 64-character hex digest")
            self.pattern = self.pattern.lower()
        elif self.kind == "text" and self.encoding == "hex":
            raise ValueError("text artifact features cannot use hex encoding")
        elif self.match_mode == "regex":
            try:
                re.compile(self.pattern)
            except re.error as exc:
                raise ValueError(f"invalid artifact regular expression: {exc}") from exc
        return self


class VerificationCreate(BaseModel):
    model_config = ConfigDict(extra="forbid")

    vulnerability_id: str = Field(min_length=1, max_length=128)
    package_name: str = Field(min_length=1, max_length=256)
    installed_version: str = Field(min_length=1, max_length=256)
    distro: str = Field(default="", max_length=128)
    version_features: list[VersionFeature] = Field(default_factory=list)
    artifact_features: list[ArtifactFeature] = Field(default_factory=list)

    fixed_version: str | None = Field(default=None, max_length=256)
    vulnerable_below: str | None = Field(default=None, max_length=256)
    patched_version_regex: str | None = Field(default=None, max_length=512)
    vulnerable_version_regex: str | None = Field(default=None, max_length=512)

    @field_validator(
        "vulnerability_id",
        "package_name",
        "installed_version",
        "distro",
        "fixed_version",
        "vulnerable_below",
        "patched_version_regex",
        "vulnerable_version_regex",
    )
    @classmethod
    def strip_text(cls, value: str | None) -> str | None:
        if value is None:
            return None
        value = value.strip()
        return value

    @field_validator("vulnerability_id", "package_name", "installed_version")
    @classmethod
    def reject_blank_required(cls, value: str) -> str:
        if not value:
            raise ValueError("field must not be blank")
        return value

    @model_validator(mode="after")
    def validate_feature_ids_and_regex(self) -> VerificationCreate:
        ids = [item.id for item in self.version_features if item.id]
        ids.extend(item.id for item in self.artifact_features if item.id)
        if len(ids) != len(set(ids)):
            raise ValueError("version and artifact feature ids must be unique")
        for field_name in ("patched_version_regex", "vulnerable_version_regex"):
            pattern = getattr(self, field_name)
            if not pattern:
                continue
            try:
                re.compile(pattern)
            except re.error as exc:
                raise ValueError(f"invalid {field_name}: {exc}") from exc
        return self


class ConfirmationCreate(BaseModel):
    model_config = ConfigDict(extra="forbid")

    conclusion: Conclusion
    confirmed_by: str = Field(min_length=1, max_length=128)
    note: str | None = Field(default=None, max_length=4000)

    @field_validator("confirmed_by", "note")
    @classmethod
    def strip_text(cls, value: str | None) -> str | None:
        if value is None:
            return None
        value = value.strip()
        return value or None


class EvidenceResult(BaseModel):
    feature_id: str
    source: Literal["version", "artifact"]
    kind: str
    signal: Signal | None
    matched: bool
    decidable: bool
    detail: str
    path: str | None = None
    observed: str | None = None


class Assessment(BaseModel):
    conclusion: Conclusion
    rationale: str
    evidence: list[EvidenceResult]
    installed_version: str
    checked_at: str


class Confirmation(BaseModel):
    conclusion: Conclusion
    confirmed_by: str
    note: str | None
    confirmed_at: str


class VerificationView(BaseModel):
    id: str
    vulnerability_id: str
    package_name: str
    distro: str
    installed_version: str
    version_features: list[VersionFeature]
    artifact_features: list[ArtifactFeature]
    status: VerificationStatus
    conclusion: Conclusion
    assessment: Assessment | None
    confirmation: Confirmation | None
    created_at: str
    updated_at: str


class VerificationList(BaseModel):
    items: list[VerificationView]
    total: int


class PackageView(BaseModel):
    id: str
    verification_id: str
    filename: str
    sha256: str
    size_bytes: int
    created_at: str
    download_url: str


class PackageList(BaseModel):
    items: list[PackageView]
    total: int

