from __future__ import annotations

import json
import sqlite3
from dataclasses import dataclass

from app.database import Database
from app.evaluator import utc_now
from app.schemas import (
    ArtifactFeature,
    Assessment,
    Conclusion,
    Confirmation,
    VerificationCreate,
    VerificationStatus,
    VerificationView,
    VersionFeature,
)


@dataclass(frozen=True, slots=True)
class VerificationRecord:
    id: str
    vulnerability_id: str
    package_name: str
    distro: str
    installed_version: str
    version_features: list[VersionFeature]
    artifact_features: list[ArtifactFeature]
    status: VerificationStatus
    assessment: Assessment | None
    conclusion: Conclusion
    confirmation: Confirmation | None
    created_at: str
    updated_at: str

    def to_view(self) -> VerificationView:
        effective_conclusion = (
            self.confirmation.conclusion if self.confirmation else self.conclusion
        )
        return VerificationView(
            id=self.id,
            vulnerability_id=self.vulnerability_id,
            package_name=self.package_name,
            distro=self.distro,
            installed_version=self.installed_version,
            version_features=self.version_features,
            artifact_features=self.artifact_features,
            status=self.status,
            conclusion=effective_conclusion,
            assessment=self.assessment,
            confirmation=self.confirmation,
            created_at=self.created_at,
            updated_at=self.updated_at,
        )


@dataclass(frozen=True, slots=True)
class PackageRecord:
    id: str
    verification_id: str
    filename: str
    sha256: str
    size_bytes: int
    content: bytes
    created_at: str


def _load_features(row: sqlite3.Row) -> tuple[list[VersionFeature], list[ArtifactFeature]]:
    version_payload = json.loads(row["version_features"])
    artifact_payload = json.loads(row["artifact_features"])
    return (
        [VersionFeature.model_validate(item) for item in version_payload],
        [ArtifactFeature.model_validate(item) for item in artifact_payload],
    )


def _load_confirmation(row: sqlite3.Row) -> Confirmation | None:
    if not row["confirmed_at"]:
        return None
    return Confirmation(
        conclusion=Conclusion(row["confirmed_conclusion"]),
        confirmed_by=row["confirmed_by"],
        note=row["confirmation_note"],
        confirmed_at=row["confirmed_at"],
    )


def _row_to_record(row: sqlite3.Row) -> VerificationRecord:
    version_features, artifact_features = _load_features(row)
    assessment = (
        Assessment.model_validate(json.loads(row["assessment"]))
        if row["assessment"]
        else None
    )
    return VerificationRecord(
        id=row["id"],
        vulnerability_id=row["vulnerability_id"],
        package_name=row["package_name"],
        distro=row["distro"],
        installed_version=row["installed_version"],
        version_features=version_features,
        artifact_features=artifact_features,
        status=VerificationStatus(row["status"]),
        assessment=assessment,
        conclusion=Conclusion(row["conclusion"]),
        confirmation=_load_confirmation(row),
        created_at=row["created_at"],
        updated_at=row["updated_at"],
    )


class VerificationRepository:
    def __init__(self, database: Database) -> None:
        self.database = database

    def create(
        self,
        verification_id: str,
        payload: VerificationCreate,
        version_features: list[VersionFeature],
        artifact_features: list[ArtifactFeature],
    ) -> VerificationRecord:
        now = utc_now()
        with self.database.session() as connection:
            connection.execute(
                """
                INSERT INTO verifications (
                    id, vulnerability_id, package_name, distro, installed_version,
                    version_features, artifact_features, status, assessment, conclusion,
                    created_at, updated_at
                ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, NULL, ?, ?, ?)
                """,
                (
                    verification_id,
                    payload.vulnerability_id,
                    payload.package_name,
                    payload.distro,
                    payload.installed_version,
                    json.dumps(
                        [item.model_dump(mode="json") for item in version_features],
                        ensure_ascii=False,
                    ),
                    json.dumps(
                        [item.model_dump(mode="json") for item in artifact_features],
                        ensure_ascii=False,
                    ),
                    VerificationStatus.PENDING.value,
                    Conclusion.UNKNOWN.value,
                    now,
                    now,
                ),
            )
        return self.get(verification_id)

    def get(self, verification_id: str) -> VerificationRecord | None:
        with self.database.session() as connection:
            row = connection.execute(
                "SELECT * FROM verifications WHERE id = ?", (verification_id,)
            ).fetchone()
        return _row_to_record(row) if row else None

    def list(
        self,
        *,
        vulnerability_id: str | None = None,
        package_name: str | None = None,
        status: VerificationStatus | None = None,
        limit: int = 50,
        offset: int = 0,
    ) -> tuple[list[VerificationRecord], int]:
        clauses: list[str] = []
        parameters: list[object] = []
        if vulnerability_id:
            clauses.append("vulnerability_id = ?")
            parameters.append(vulnerability_id)
        if package_name:
            clauses.append("package_name = ?")
            parameters.append(package_name)
        if status:
            clauses.append("status = ?")
            parameters.append(status.value)
        where = f"WHERE {' AND '.join(clauses)}" if clauses else ""
        with self.database.session() as connection:
            total = connection.execute(
                f"SELECT COUNT(*) FROM verifications {where}", parameters
            ).fetchone()[0]
            rows = connection.execute(
                f"""
                SELECT * FROM verifications {where}
                ORDER BY created_at DESC, id DESC
                LIMIT ? OFFSET ?
                """,
                [*parameters, limit, offset],
            ).fetchall()
        return [_row_to_record(row) for row in rows], total

    def save_assessment(
        self,
        verification_id: str,
        assessment: Assessment,
    ) -> VerificationRecord:
        with self.database.session() as connection:
            connection.execute(
                """
                UPDATE verifications
                SET assessment = ?, conclusion = ?, status = ?, confirmed_conclusion = NULL,
                    confirmed_by = NULL, confirmation_note = NULL, confirmed_at = NULL,
                    updated_at = ?
                WHERE id = ?
                """,
                (
                    assessment.model_dump_json(),
                    assessment.conclusion.value,
                    VerificationStatus.ASSESSED.value,
                    utc_now(),
                    verification_id,
                ),
            )
        return self.get(verification_id)

    def confirm(
        self,
        verification_id: str,
        conclusion: Conclusion,
        confirmed_by: str,
        note: str | None,
    ) -> VerificationRecord:
        now = utc_now()
        with self.database.session() as connection:
            connection.execute(
                """
                UPDATE verifications
                SET status = ?, confirmed_conclusion = ?, confirmed_by = ?,
                    confirmation_note = ?, confirmed_at = ?, updated_at = ?
                WHERE id = ?
                """,
                (
                    VerificationStatus.CONFIRMED.value,
                    conclusion.value,
                    confirmed_by,
                    note,
                    now,
                    now,
                    verification_id,
                ),
            )
        return self.get(verification_id)

    def add_package(
        self,
        package_id: str,
        verification_id: str,
        filename: str,
        sha256: str,
        content: bytes,
        created_at: str,
    ) -> PackageRecord:
        with self.database.session() as connection:
            connection.execute(
                """
                INSERT INTO verification_packages (
                    id, verification_id, filename, sha256, size_bytes, content, created_at
                ) VALUES (?, ?, ?, ?, ?, ?, ?)
                """,
                (
                    package_id,
                    verification_id,
                    filename,
                    sha256,
                    len(content),
                    content,
                    created_at,
                ),
            )
        package = self.get_package(package_id)
        assert package is not None
        return package

    def get_package(self, package_id: str) -> PackageRecord | None:
        with self.database.session() as connection:
            row = connection.execute(
                "SELECT * FROM verification_packages WHERE id = ?", (package_id,)
            ).fetchone()
        if row is None:
            return None
        return PackageRecord(
            id=row["id"],
            verification_id=row["verification_id"],
            filename=row["filename"],
            sha256=row["sha256"],
            size_bytes=row["size_bytes"],
            content=bytes(row["content"]),
            created_at=row["created_at"],
        )

    def list_packages(self, verification_id: str) -> list[PackageRecord]:
        with self.database.session() as connection:
            rows = connection.execute(
                """
                SELECT * FROM verification_packages
                WHERE verification_id = ?
                ORDER BY created_at DESC, id DESC
                """,
                (verification_id,),
            ).fetchall()
        return [
            PackageRecord(
                id=row["id"],
                verification_id=row["verification_id"],
                filename=row["filename"],
                sha256=row["sha256"],
                size_bytes=row["size_bytes"],
                content=bytes(row["content"]),
                created_at=row["created_at"],
            )
            for row in rows
        ]

