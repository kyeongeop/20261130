def test_health_and_sources(client):
    assert client.get("/health").json() == {"status": "ok"}
    assert client.get("/sources").json()["sources"] == [
        "nvd",
        "osv",
        "vendor_csv",
    ]


def test_import_endpoint_and_case_listing(client, fixture_paths):
    response = client.post(
        "/imports",
        json={"source": "osv", "file_path": str(fixture_paths["osv"])},
    )
    assert response.status_code == 201
    assert response.json()["created"] == 3

    listing = client.get("/cases").json()
    assert listing["total"] == 3
    assert len(listing["items"]) == 3


def test_reimport_via_api_does_not_duplicate_cases(
    client, fixture_paths
):
    payload = {
        "source": "nvd",
        "file_path": str(fixture_paths["nvd"]),
    }
    first = client.post("/imports", json=payload).json()
    second = client.post("/imports", json=payload).json()

    assert first["created"] == 3
    assert second["skipped"] == 3
    assert client.get("/cases").json()["total"] == 3
    assert len(client.get("/imports").json()) == 2


def test_case_detail_aggregates_records_and_references(
    client, fixture_paths
):
    for source in ("osv", "nvd", "vendor_csv"):
        client.post(
            "/imports",
            json={
                "source": source,
                "file_path": str(fixture_paths[source]),
            },
        )

    cases = client.get("/cases").json()["items"]
    ws_case = next(
        item for item in cases if item["cve_id"] == "CVE-2024-37890"
    )
    detail = client.get(f"/cases/{ws_case['id']}").json()

    assert len(detail["advisories"]) == 3
    ws_package = next(
        package
        for package in detail["packages"]
        if package["purl"] == "pkg:npm/ws"
    )
    assert ws_package["ranges"][0]["events"][0] == {
        "introduced": "8.0.0"
    }
    assert any(
        ref["url"].startswith("https://nvd.nist.gov/")
        for ref in detail["references"]
    )
    assert all(
        isinstance(item["raw_record"], dict)
        for item in detail["advisories"]
    )


def test_advisory_detail_returns_raw_record(client, fixture_paths):
    client.post(
        "/imports",
        json={
            "source": "vendor_csv",
            "file_path": str(fixture_paths["vendor_csv"]),
        },
    )
    listing = client.get("/cases").json()["items"]
    case = client.get(f"/cases/{listing[0]['id']}").json()
    advisory_id = case["advisories"][0]["id"]
    advisory = client.get(f"/advisories/{advisory_id}").json()

    assert advisory["source"] == "vendor_csv"
    assert advisory["raw_record"]["advisory_id"].startswith("VSA-")


def test_severity_filter_and_404s(client, fixture_paths):
    client.post(
        "/imports",
        json={
            "source": "nvd",
            "file_path": str(fixture_paths["nvd"]),
        },
    )
    critical = client.get(
        "/cases", params={"severity": "critical"}
    ).json()
    assert critical["total"] == 1
    assert critical["items"][0]["cve_id"] == "CVE-2021-44228"
    assert client.get("/cases/9999").status_code == 404
    assert client.get("/advisories/9999").status_code == 404


def test_import_validation_errors(client, fixture_paths):
    bad_source = client.post(
        "/imports",
        json={"source": "nope", "file_path": str(fixture_paths["osv"])},
    )
    assert bad_source.status_code == 400

    missing_file = client.post(
        "/imports",
        json={"source": "osv", "file_path": "/no/such/file.json"},
    )
    assert missing_file.status_code == 404
