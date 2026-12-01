from __future__ import annotations

import re
import uuid
from pathlib import Path

from app.config import Settings
from app.evaluator import assess
from app.package import build_verification_package
from app.repository import PackageRecord, VerificationRecord, VerificationRepository
from app.schemas import (
    ArtifactFeature,
    ConfirmationCreate,
    PackageList,
    PackageView,
    VerificationCreate,
    VerificationList,
    VerificationStatus,
    VerificationView,
    VersionFeature,
)


class ServiceError(Exception):
    status_code = 400


class NotFoundError(ServiceError):
    status_code = 404


class ConflictError(ServiceError):
    status_code = 409


def _next_feature_id(prefix: str, used: set[str]) -> str:
    index = 1
    while f"{prefix}-{index}" in used:
        index += 1
    generated = f"{prefix}-{index}"
    used.add(generated)
    return generated


def _normalize_features(
    payload: VerificationCreate,
) -> tuple[list[VersionFeature], list[ArtifactFeature]]:
    version_features = [item.model_copy(deep=True) for item in payload.version_features]
    artifact_features = [item.model_copy(deep=True) for item in payload.artifact_features]
    used_ids = {item.id for item in [*version_features, *artifact_features] if item.id}

    if payload.fixed_version:
        version_features.append(
            VersionFeature(
                id=_next_feature_id("fixed-version", used_ids),
                kind="compare",
                signal="patched",
                operator=">=",
                value=payload.fixed_version,
                description="installed version is at or above the fixed version",
            )
        )
        version_features.append(
            VersionFeature(
                id=_next_feature_id("below-fixed-version", used_ids),
                kind="compare",
                signal="vulnerable",
                operator="<",
                value=payload.fixed_version,
                description="installed version is below the fixed version",
            )
        )
    if payload.vulnerable_below:
        version_features.append(
            VersionFeature(
                id=_next_feature_id("vulnerable-below", used_ids),
                kind="compare",
                signal="vulnerable",
                operator="<",
                value=payload.vulnerable_below,
                description="installed version is below the vulnerable-range boundary",
            )
        )
    if payload.patched_version_regex:
        version_features.append(
            VersionFeature(
                id=_next_feature_id("patched-version-pattern", used_ids),
                kind="regex",
                signal="patched",
                pattern=payload.patched_version_regex,
                description="installed version matches the patched distro revision pattern",
            )
        )
    if payload.vulnerable_version_regex:
        version_features.append(
            VersionFeature(
                id=_next_feature_id("vulnerable-version-pattern", used_ids),
                kind="regex",
                signal="vulnerable",
                pattern=payload.vulnerable_version_regex,
                description="installed version matches the vulnerable distro revision pattern",
            )
        )

    return version_features, artifact_features


def _package_filename(record: VerificationRecord) -> str:
    raw = f"{record.vulnerability_id}_{record.package_name}_{record.id[:8]}"
    safe = re.sub(r"[^A-Za-z0-9._-]+", "-", raw).strip("-._") or record.id[:8]
    return f"{safe}.zip"


class VerificationService:
    def __init__(self, repository: VerificationRepository, settings: Settings) -> None:
        self.repository = repository
        self.settings = settings

    def create(self, payload: VerificationCreate) -> VerificationView:
        version_features, artifact_features = _normalize_features(payload)
        record = self.repository.create(
            verification_id=str(uuid.uuid4()),
            payload=payload,
            version_features=version_features,
            artifact_features=artifact_features,
        )
        return record.to_view()

    def get(self, verification_id: str) -> VerificationView:
        return self._require(verification_id).to_view()

    def _require(self, verification_id: str) -> VerificationRecord:
        record = self.repository.get(verification_id)
        if record is None:
            raise NotFoundError(f"verification {verification_id} was not found")
        return record

    def list(
        self,
        *,
        vulnerability_id: str | None,
        package_name: str | None,
        status: VerificationStatus | None,
        limit: int,
        offset: int,
    ) -> VerificationList:
        records, total = self.repository.list(
            vulnerability_id=vulnerability_id,
            package_name=package_name,
            status=status,
            limit=limit,
            offset=offset,
        )
        return VerificationList(items=[item.to_view() for item in records], total=total)

    def evaluate(self, verification_id: str) -> VerificationView:
        record = self._require(verification_id)
        assessment = assess(
            installed_version=record.installed_version,
            distro=record.distro,
            version_features=record.version_features,
            artifact_features=record.artifact_features,
            settings=self.settings,
        )
        updated = self.repository.save_assessment(verification_id, assessment)
        if updated is None:
            raise NotFoundError(f"verification {verification_id} was not found")
        return updated.to_view()

    def confirm(
        self,
        verification_id: str,
        payload: ConfirmationCreate,
    ) -> VerificationView:
        record = self._require(verification_id)
        if record.assessment is None:
            raise ConflictError("run patch existence verification before confirming")
        if payload.conclusion != record.assessment.conclusion and not payload.note:
            raise ConflictError(
                "a note is required when the confirmed conclusion overrides the assessment"
            )
        updated = self.repository.confirm(
            verification_id,
            conclusion=payload.conclusion,
            confirmed_by=payload.confirmed_by,
            note=payload.note,
        )
        if updated is None:
            raise NotFoundError(f"verification {verification_id} was not found")
        return updated.to_view()

    def create_package(self, verification_id: str) -> PackageView:
        record = self._require(verification_id)
        if record.status != VerificationStatus.CONFIRMED or record.confirmation is None:
            raise ConflictError("manual confirmation is required before package generation")

        package_id = str(uuid.uuid4())
        content, sha256, created_at = build_verification_package(
            record=record,
            package_id=package_id,
            package_version=self.settings.package_version,
            versions_module_path=Path(__file__).with_name("versions.py"),
            max_scan_bytes=self.settings.max_scan_bytes,
        )
        package = self.repository.add_package(
            package_id=package_id,
            verification_id=verification_id,
            filename=_package_filename(record),
            sha256=sha256,
            content=content,
            created_at=created_at,
        )
        return self.package_view(package)

    def list_packages(self, verification_id: str) -> PackageList:
        self._require(verification_id)
        packages = self.repository.list_packages(verification_id)
        return PackageList(items=[self.package_view(item) for item in packages], total=len(packages))

    def get_package(self, package_id: str) -> PackageRecord:
        package = self.repository.get_package(package_id)
        if package is None:
            raise NotFoundError(f"package {package_id} was not found")
        return package

    def package_view(self, package: PackageRecord) -> PackageView:
        return PackageView(
            id=package.id,
            verification_id=package.verification_id,
            filename=package.filename,
            sha256=package.sha256,
            size_bytes=package.size_bytes,
            created_at=package.created_at,
            download_url=f"/api/v1/packages/{package.id}/download",
        )

