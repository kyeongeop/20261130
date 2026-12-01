from __future__ import annotations

from conftest import create_case


def test_shared_alias_creates_suggestion_without_automatic_merge(client):
    first = create_case(
        client,
        title="NVD 案件",
        source="NVD",
        external_id="CVE-2026-4001",
        aliases=["GHSA-abcd-efgh-ijkl"],
        assignee="林澜",
        description="A crafted certificate causes an out-of-bounds read.",
        evidence=[
            {
                "kind": "advisory",
                "label": "NVD 通告",
                "url": "https://nvd.example/CVE-2026-4001",
                "excerpt": "CVSS 7.5",
            }
        ],
    )
    second = create_case(
        client,
        title="GHSA 案件",
        source="GHSA",
        external_id="GHSA-abcd-efgh-ijkl",
        aliases=["CVE-2026-4001"],
        assignee="陈默",
        description=(
            "Certificate policy validation can read past a buffer boundary.\n"
            "Affected: >= 3.0.0, < 3.0.18."
        ),
        evidence=[
            {
                "kind": "patch",
                "label": "修复提交",
                "url": "https://github.example/patch",
                "excerpt": "Validate policy tree depth.",
            }
        ],
    )

    cases = client.get("/api/cases").json()
    assert len(cases) == 2
    assert {item["id"] for item in cases} == {first["id"], second["id"]}
    assert all(not item["is_merged"] for item in cases)

    suggestions = client.get("/api/merge-suggestions").json()
    assert len(suggestions) == 1
    assert suggestions[0]["matched_aliases"] == [
        "CVE-2026-4001",
        "GHSA-ABCD-EFGH-IJKL",
    ]

    preview = client.get(
        f"/api/merge-suggestions/{suggestions[0]['id']}"
    ).json()
    assert preview["left_detail"]["source_records"][0]["evidence"][0][
        "label"
    ] in {"NVD 通告", "修复提交"}
    assert preview["right_detail"]["source_records"][0]["evidence"][0][
        "label"
    ] in {"NVD 通告", "修复提交"}
    assert preview["cross_source_comparison"]["matched_aliases"]


def test_manual_confirmation_merge_and_split_restore_history(client):
    first = create_case(
        client,
        title="来源甲",
        source="NVD",
        external_id="CVE-2026-5001",
        aliases=["SHARED-5001"],
        assignee="Alice",
        description="Source A description",
        evidence=[{"label": "A evidence", "excerpt": "A proof"}],
    )
    second = create_case(
        client,
        title="来源乙",
        source="GHSA",
        external_id="GHSA-5001",
        aliases=["SHARED-5001"],
        assignee="Bob",
        description="Source B description with extra detail",
        evidence=[{"label": "B evidence", "excerpt": "B proof"}],
    )
    client.post(
        f"/api/cases/{first['id']}/comments",
        json={"author": "Alice", "body": "甲的原始评论"},
    )
    client.post(
        f"/api/cases/{second['id']}/comments",
        json={"author": "Bob", "body": "乙的原始评论"},
    )
    suggestion_id = client.get("/api/merge-suggestions").json()[0]["id"]

    unconfirmed = client.post(
        f"/api/merge-suggestions/{suggestion_id}/confirm",
        json={"confirmed_by": "reviewer", "confirm": False},
    )
    assert unconfirmed.status_code == 400
    assert len(client.get("/api/cases").json()) == 2

    merged_response = client.post(
        f"/api/merge-suggestions/{suggestion_id}/confirm",
        json={
            "confirmed_by": "reviewer",
            "confirm": True,
            "note": "描述指向同一组件与缺陷路径",
        },
    )
    assert merged_response.status_code == 200, merged_response.text
    merged = merged_response.json()
    assert merged["id"] == first["id"]
    assert len(merged["members"]) == 2
    assert {item["assignee"] for item in merged["members"]} == {"Alice", "Bob"}
    assert {item["author"] for item in merged["comments"]} == {"Alice", "Bob"}
    assert len(merged["source_records"]) == 2
    assert {record["evidence"][0]["label"] for record in merged["source_records"]} == {
        "A evidence",
        "B evidence",
    }
    comparison = merged["description_comparison"]
    assert comparison["baseline_record_id"] == merged["source_records"][0]["id"]
    assert any(item["diff"] for item in comparison["items"])
    assert client.get("/api/cases").json()[0]["member_count"] == 2

    reassigned = client.post(
        f"/api/cases/{first['id']}/assignee",
        json={"assignee": "Carol", "assigned_by": "reviewer"},
    )
    assert reassigned.status_code == 200
    assert reassigned.json()["assignee"] == "Carol"

    split_response = client.post(
        f"/api/cases/{first['id']}/split",
        json={
            "case_ids": [second["id"]],
            "confirmed_by": "reviewer",
            "confirm": True,
            "note": "来源版本范围不同，恢复独立跟踪",
        },
    )
    assert split_response.status_code == 200, split_response.text
    split = split_response.json()
    restored = split["restored_cases"][0]
    assert restored["id"] == second["id"]
    assert restored["assignee"] == "Bob"
    assert [comment["body"] for comment in restored["comments"]] == ["乙的原始评论"]
    assert [record["source"] for record in restored["source_records"]] == ["GHSA"]
    remaining = split["remaining_case"]
    assert remaining["assignee"] == "Carol"
    assert [comment["body"] for comment in remaining["comments"]] == ["甲的原始评论"]
    assert {item["assignee"] for item in remaining["assignments"]} == {
        "Alice",
        "Carol",
    }
    assert len(client.get("/api/cases").json()) == 2


def test_aliases_propagate_after_manual_merge(client):
    first = create_case(
        client,
        title="甲",
        source="NVD",
        external_id="CVE-2026-6001",
        aliases=["BRIDGE-6001"],
    )
    second = create_case(
        client,
        title="乙",
        source="GHSA",
        external_id="GHSA-6001",
        aliases=["BRIDGE-6001", "DOWNSTREAM-6001"],
    )
    third = create_case(
        client,
        title="丙",
        source="OSV",
        external_id="OSV-6001",
        aliases=["DOWNSTREAM-6001"],
    )
    assert client.get("/api/merge-suggestions").json()

    response = client.post(
        "/api/cases/merge",
        json={
            "primary_case_id": first["id"],
            "merged_case_ids": [second["id"]],
            "confirmed_by": "reviewer",
            "confirm": True,
            "note": "共享桥接别名",
        },
    )
    assert response.status_code == 200, response.text
    pending = client.get("/api/merge-suggestions").json()
    pairs = {
        frozenset((item["left_case"]["id"], item["right_case"]["id"]))
        for item in pending
    }
    assert frozenset((first["id"], third["id"])) in pairs
    assert frozenset((second["id"], third["id"])) not in pairs

    rejected = client.post(
        f"/api/merge-suggestions/{pending[0]['id']}/reject",
        json={"decided_by": "reviewer", "note": "版本线不同"},
    )
    assert rejected.status_code == 200
    assert rejected.json()["status"] == "rejected"


def test_manual_merge_restores_all_original_cases_in_one_split(client):
    cases = [
        create_case(
            client,
            title=f"来源 {index}",
            source=f"DB{index}",
            external_id=f"EXT-700{index}",
            aliases=["SHARED-7000"],
            assignee=f"owner-{index}",
            description=f"description {index}",
        )
        for index in range(1, 4)
    ]
    merged = client.post(
        "/api/cases/merge",
        json={
            "primary_case_id": cases[0]["id"],
            "merged_case_ids": [cases[1]["id"], cases[2]["id"]],
            "confirmed_by": "reviewer",
            "confirm": True,
        },
    )
    assert merged.status_code == 200, merged.text
    assert merged.json()["member_count"] == 3
    assert merged.json()["split_candidate_case_ids"] == [
        cases[1]["id"],
        cases[2]["id"],
    ]

    split = client.post(
        f"/api/cases/{cases[0]['id']}/split",
        json={
            "case_ids": merged.json()["split_candidate_case_ids"],
            "confirmed_by": "reviewer",
            "confirm": True,
        },
    )
    assert split.status_code == 200, split.text
    assert {
        item["id"]: item["assignee"] for item in split.json()["restored_cases"]
    } == {
        cases[1]["id"]: "owner-2",
        cases[2]["id"]: "owner-3",
    }
