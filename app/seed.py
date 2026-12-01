from __future__ import annotations

import os
from pathlib import Path

from app.database import Database
from app.main import DEFAULT_DB_PATH
from app.schemas import (
    CaseCreate,
    CommentCreate,
    EvidenceCreate,
    SourceRecordCreate,
)
from app.service import TriageService


def seed() -> None:
    database_path = Path(os.getenv("TRIAGE_DB_PATH", DEFAULT_DB_PATH))
    database = Database(database_path)
    database.initialize()
    service = TriageService(database)
    if service.list_cases():
        print("Database already contains cases; seed skipped.")
        return

    nvd = service.create_case(
        CaseCreate(
            title="OpenSSL X.509 名称约束越界读取",
            summary="TLS 服务在解析恶意证书链时可能越界读取，等待验证影响版本。",
            assignee="林澜",
            source_record=SourceRecordCreate(
                source="NVD",
                external_id="CVE-2026-1001",
                title="OpenSSL X.509 name constraints out-of-bounds read",
                description=(
                    "A flaw in X.509 name constraint processing allows a remote "
                    "attacker to trigger an out-of-bounds read while validating a "
                    "crafted certificate chain."
                ),
                url="https://nvd.example/CVE-2026-1001",
                aliases=["GHSA-7xq2-9m4p-r8w3"],
                evidence=[
                    EvidenceCreate(
                        kind="advisory",
                        label="NVD 原始通告",
                        url="https://nvd.example/CVE-2026-1001",
                        excerpt="CVSS 3.1: 7.5；受影响组件：X509_VERIFY_PARAM。",
                    )
                ],
            ),
        )
    )
    service.add_comment(
        nvd["id"],
        CommentCreate(
            author="林澜",
            body="已确认载荷来自证书链，不涉及客户端证书校验路径。",
        ),
    )

    ghsa = service.create_case(
        CaseCreate(
            title="OpenSSL certificate policy validation crash",
            summary="GitHub Advisory 对同一缺陷提供了修复提交与受影响版本范围。",
            assignee="陈默",
            source_record=SourceRecordCreate(
                source="GHSA",
                external_id="GHSA-7xq2-9m4p-r8w3",
                title="OpenSSL certificate policy validation crash",
                description=(
                    "OpenSSL versions before the patched release can crash or "
                    "read past a buffer boundary when a certificate contains an "
                    "unusually nested policy constraint. The issue is limited to "
                    "certificate chain validation."
                ),
                url="https://github.example/advisories/GHSA-7xq2-9m4p-r8w3",
                aliases=["CVE-2026-1001"],
                evidence=[
                    EvidenceCreate(
                        kind="patch",
                        label="修复提交",
                        url="https://github.example/openssl/commit/abc123",
                        excerpt="Validate policy tree depth before walking nodes.",
                    ),
                    EvidenceCreate(
                        kind="affected",
                        label="受影响版本",
                        url="https://github.example/advisories/GHSA-7xq2-9m4p-r8w3",
                        excerpt=">= 3.0.0, < 3.0.18；>= 3.1.0, < 3.1.10。",
                    ),
                ],
            ),
        )
    )
    service.add_comment(
        ghsa["id"],
        CommentCreate(
            author="陈默",
            body="GHSA 描述包含受影响版本上限，可与 NVD 记录互补。",
        ),
    )

    print(
        "Seeded cases "
        f"#{nvd['id']} and #{ghsa['id']}; "
        "one pending alias merge suggestion was created in "
        f"{database_path}."
    )


if __name__ == "__main__":
    seed()
