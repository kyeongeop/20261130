from __future__ import annotations


def add_evidence(client, vulnerability_id: int, kind: str, reference: str, detail: str = ""):
    return client.post(
        f"/vulnerabilities/{vulnerability_id}/evidence",
        data={"kind": kind, "reference": reference, "detail": detail},
        follow_redirects=True,
    )


def test_dashboard_lists_repository_fixtures(client):
    response = client.get("/")

    assert response.status_code == 200
    assert "下载服务存在 SSRF" in response.text
    assert "审计日志查询未校验租户边界" in response.text
    assert "文件预览接口可通过 SVG" in response.text
    assert "待复核" in response.text


def test_closure_page_offers_structured_evidence_area(client):
    response = client.get("/vulnerabilities/1/close")

    assert response.status_code == 200
    assert "修复证据区" in response.text
    for label in ("关联提交", "回归测试", "发布版本", "验证人"):
        assert label in response.text
    assert 'name="kind"' in response.text
    assert 'name="reference"' in response.text
    assert "只能进入待复核" in response.text


def test_multiple_evidence_of_same_kind_is_preserved(client, query):
    first = add_evidence(
        client,
        1,
        "commit",
        "https://git.example.com/platform/download/commit/aaa111",
        "限制内网地址。",
    )
    second = add_evidence(
        client,
        1,
        "commit",
        "https://git.example.com/platform/download/commit/bbb222",
        "补充重定向二次校验。",
    )

    assert first.status_code == 200
    assert second.status_code == 200
    rows = query(
        """
        SELECT kind, reference FROM remediation_evidence
        WHERE vulnerability_id = 1 ORDER BY id
        """
    )
    assert [row["reference"] for row in rows] == [
        "https://git.example.com/platform/download/commit/aaa111",
        "https://git.example.com/platform/download/commit/bbb222",
    ]
    assert "已提供 2 条" in second.text
    assert "bbb222" in second.text


def test_missing_evidence_can_only_enter_pending_review(client, query):
    add_evidence(client, 1, "commit", "abc1234", "修复元数据访问。")
    add_evidence(
        client,
        1,
        "regression_test",
        "tests/download/test_ssrf.py::test_private_addresses_rejected",
    )

    response = client.post(
        "/vulnerabilities/1/closure",
        data={"decision_note": "完成开发自测，等待发布与安全复核。"},
        follow_redirects=True,
    )

    assert response.status_code == 200
    vulnerability = query(
        "SELECT status, closed_at FROM vulnerabilities WHERE id = 1"
    )[0]
    assert vulnerability["status"] == "pending_review"
    assert vulnerability["closed_at"] is None
    assert "缺少：发布版本、验证人" in response.text

    review = query(
        """
        SELECT outcome, missing_kinds, note FROM closure_reviews
        WHERE vulnerability_id = 1
        """
    )[0]
    assert review["outcome"] == "pending_review"
    assert review["missing_kinds"] == '["release_version", "verifier"]'
    assert review["note"] == "完成开发自测，等待发布与安全复核。"


def test_complete_multi_evidence_packet_closes_vulnerability(client, query):
    refs = [
        ("commit", "commit/aaa111"),
        ("commit", "commit/bbb222"),
        ("regression_test", "tests/test_ssrf.py::test_redirect_rejected"),
        ("regression_test", "tests/test_ssrf.py::test_metadata_endpoint_blocked"),
        ("release_version", "download-service v4.12.0"),
        ("verifier", "安全验证组 / 陈一帆"),
        ("verifier", "SRE / 李知远"),
    ]
    for kind, reference in refs:
        response = add_evidence(client, 1, kind, reference)
        assert response.status_code == 200

    response = client.post(
        "/vulnerabilities/1/closure",
        data={"decision_note": "生产复测通过，原 SSRF 利用链失效。"},
        follow_redirects=True,
    )

    assert response.status_code == 200
    vulnerability = query(
        "SELECT status, closed_at FROM vulnerabilities WHERE id = 1"
    )[0]
    assert vulnerability["status"] == "closed"
    assert vulnerability["closed_at"]
    assert "四类修复证据已齐备，漏洞已关闭" in response.text
    assert "闭环完成" in response.text

    evidence = query(
        "SELECT kind, reference FROM remediation_evidence WHERE vulnerability_id = 1"
    )
    assert len(evidence) == 7
    assert sum(row["kind"] == "commit" for row in evidence) == 2
    assert sum(row["kind"] == "verifier" for row in evidence) == 2

    review = query(
        "SELECT outcome, missing_kinds FROM closure_reviews WHERE vulnerability_id = 1"
    )[0]
    assert review["outcome"] == "closed"
    assert review["missing_kinds"] == "[]"


def test_pending_review_can_close_after_remaining_evidence_arrives(client, query):
    add_evidence(client, 2, "release_version", "audit-service v3.6.0")
    add_evidence(client, 2, "verifier", "应用安全 / 赵敏")

    client.post("/vulnerabilities/2/close", follow_redirects=True)

    vulnerability = query(
        "SELECT status, closed_at FROM vulnerabilities WHERE id = 2"
    )[0]
    assert vulnerability["status"] == "closed"
    assert vulnerability["closed_at"]


def test_blank_evidence_is_rejected(client, query):
    response = add_evidence(client, 1, "commit", "   ", "只有空白")

    assert response.status_code == 422
    assert "证据内容不能为空" in response.text
    assert query(
        "SELECT COUNT(*) AS total FROM remediation_evidence WHERE vulnerability_id = 1"
    )[0]["total"] == 0


def test_closed_vulnerability_evidence_is_frozen(client, query):
    before = query(
        "SELECT COUNT(*) AS total FROM remediation_evidence WHERE vulnerability_id = 3"
    )[0]["total"]

    response = add_evidence(client, 3, "commit", "late-commit")

    assert response.status_code == 409
    assert "证据已冻结" in response.text
    after = query(
        "SELECT COUNT(*) AS total FROM remediation_evidence WHERE vulnerability_id = 3"
    )[0]["total"]
    assert after == before


def test_health_endpoint(client):
    response = client.get("/health")

    assert response.status_code == 200
    assert response.json() == {"status": "ok"}
