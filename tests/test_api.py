from __future__ import annotations


def _case_payload(**overrides) -> dict:
    payload = {
        "title": "外网 RCE",
        "reachability": "internet",
        "exposure": "public_service",
        "data_level": "public",
        "discovered_at": "2026-12-01T00:00:00Z",
    }
    payload.update(overrides)
    return payload


def test_health(client):
    response = client.get("/health")
    assert response.status_code == 200
    assert response.json()["fallback_deadline_days"] == 7


def test_seed_rules_are_listed_in_priority_order(client):
    response = client.get("/rules")
    assert response.status_code == 200
    rules = response.json()
    assert len(rules) == 6
    priorities = [rule["priority"] for rule in rules]
    assert priorities == sorted(priorities)
    assert all(rule["version"] == 1 for rule in rules)


def test_create_case_returns_matched_rule_and_due_date(client):
    response = client.post("/cases", json=_case_payload())
    assert response.status_code == 201
    body = response.json()
    assert body["matched_rule_name"] == "互联网可达漏洞"
    assert body["matched_rule_version"] == 1
    assert body["deadline_days"] == 7
    assert body["due_at"] == "2026-12-08T00:00:00Z"
    assert body["fallback_used"] is False


def test_evaluation_preview_does_not_persist(client):
    response = client.post(
        "/evaluations",
        json=_case_payload(data_level="confidential"),
    )
    assert response.status_code == 200
    body = response.json()
    assert body["matched_rule_name"] == "互联网暴露且高敏感数据"
    assert body["base_deadline_days"] == 3
    assert client.get("/cases").json() == []


def test_rule_update_versions_and_requires_explicit_recalc(client):
    case = client.post("/cases", json=_case_payload()).json()
    rule_id = case["matched_rule_id"]

    updated = client.patch(f"/rules/{rule_id}", json={"deadline_days": 2})
    assert updated.status_code == 200
    assert updated.json()["version"] == 2

    untouched = client.get(f"/cases/{case['id']}").json()
    assert untouched["deadline_days"] == 7
    assert untouched["matched_rule_version"] == 1

    recalculated = client.post(f"/cases/{case['id']}/recalculate")
    assert recalculated.status_code == 200
    body = recalculated.json()
    assert body["deadline_days"] == 2
    assert body["matched_rule_version"] == 2
    assert body["due_at"] == "2026-12-03T00:00:00Z"


def test_batch_recalc_endpoint(client):
    first = client.post("/cases", json=_case_payload()).json()
    client.post(
        "/cases",
        json=_case_payload(title="内网问题", reachability="internal", exposure="restricted"),
    ).json()
    client.patch(f"/rules/{first['matched_rule_id']}", json={"deadline_days": 2})

    response = client.post("/recalculations")
    assert response.status_code == 200
    body = response.json()
    assert body["recalculated"] == 2
    assert body["changed"] == 1
    assert body["policy_version_after"] >= body["policy_version_before"]
    assert len(body["cases"]) == 2


def test_exception_then_recalc_extends_due_date(client):
    case = client.post("/cases", json=_case_payload()).json()
    created = client.post(
        "/exceptions",
        json={
            "case_id": case["id"],
            "reason": "补偿控制已部署",
            "extension_days": 10,
        },
    )
    assert created.status_code == 201
    assert client.get(f"/cases/{case['id']}/exceptions").status_code == 200

    before = client.get(f"/cases/{case['id']}").json()
    assert before["extension_days"] == 0

    recalculated = client.post(f"/cases/{case['id']}/recalculate").json()
    assert recalculated["extension_days"] == 10
    assert recalculated["due_at"] == "2026-12-18T00:00:00Z"


def test_create_rule_takes_effect_for_new_case(client):
    created = client.post(
        "/rules",
        json={
            "name": "最高优先级紧急规则",
            "priority": 1,
            "deadline_days": 1,
            "condition": {"reachability": "internet"},
        },
    )
    assert created.status_code == 201
    case = client.post("/cases", json=_case_payload()).json()
    assert case["matched_rule_name"] == "最高优先级紧急规则"
    assert case["deadline_days"] == 1


def test_disabled_rule_is_skipped(client):
    rules = client.get("/rules").json()
    internet_rule = next(rule for rule in rules if rule["name"] == "互联网可达漏洞")
    client.patch(f"/rules/{internet_rule['id']}", json={"enabled": False})

    case = client.post(
        "/cases",
        json=_case_payload(
            data_level="public",
        ),
    ).json()
    assert case["matched_rule_name"] != "互联网可达漏洞"


def test_delete_referenced_rule_returns_409(client):
    case = client.post("/cases", json=_case_payload()).json()
    response = client.delete(f"/rules/{case['matched_rule_id']}")
    assert response.status_code == 409


def test_unknown_case_returns_404(client):
    assert client.get("/cases/999").status_code == 404
    assert client.post("/cases/999/recalculate").status_code == 404


def test_validation_error_on_bad_enum(client):
    response = client.post("/cases", json=_case_payload(reachability="vpn-only"))
    assert response.status_code == 422
