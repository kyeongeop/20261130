from app.importers import get_importer, known_sources
from app.models import Severity


def test_registry_lists_three_sources():
    assert known_sources() == ["nvd", "osv", "vendor_csv"]


def test_osv_importer_normalizes_fields(fixture_paths):
    advisories = get_importer("osv").load(fixture_paths["osv"])
    assert len(advisories) == 3

    ws = next(
        item for item in advisories if item.cve_id == "CVE-2024-37890"
    )
    assert ws.source == "osv"
    assert ws.source_uid == "CVE-2024-37890"
    assert ws.severity == Severity.HIGH
    assert ws.cvss_score == 7.5
    assert ws.packages[0].purl == "pkg:npm/ws"
    assert ws.packages[0].ranges[0].events == [
        {"introduced": "8.0.0"},
        {"fixed": "8.17.1"},
    ]


def test_osv_alias_and_raw_record(fixture_paths):
    advisories = get_importer("osv").load(fixture_paths["osv"])
    gem = next(
        item
        for item in advisories
        if item.source_uid == "GHSA-78xj-cgh5-2h22"
    )
    assert gem.cve_id == "CVE-2024-29039"
    assert gem.packages[0].purl == "pkg:gem/http"
    assert gem.raw.payload["id"] == "GHSA-78xj-cgh5-2h22"
    assert len(gem.raw.content_hash) == 64


def test_nvd_importer_normalizes_cpe_and_metrics(fixture_paths):
    advisories = get_importer("nvd").load(fixture_paths["nvd"])
    log4shell = next(
        item
        for item in advisories
        if item.source_uid == "CVE-2021-44228"
    )
    assert log4shell.severity == Severity.CRITICAL
    assert log4shell.cvss_score == 10.0
    package = log4shell.packages[0]
    assert package.purl == "pkg:maven/apache/log4j-core"
    assert package.ranges[0].events == [
        {"introduced": "2.0.0"},
        {"fixed": "2.15.0"},
    ]
    assert all(package.name != "server" for package in log4shell.packages)


def test_nvd_dedupes_same_purl_across_cpe_matches(fixture_paths):
    advisories = get_importer("nvd").load(fixture_paths["nvd"])
    urllib3 = next(
        item
        for item in advisories
        if item.source_uid == "CVE-2023-45803"
    )
    assert {package.purl for package in urllib3.packages} == {
        "pkg:pypi/urllib3"
    }
    assert len(urllib3.packages[0].ranges) == 2


def test_vendor_csv_groups_rows_and_maps_chinese(fixture_paths):
    advisories = get_importer("vendor_csv").load(
        fixture_paths["vendor_csv"]
    )
    assert [item.source_uid for item in advisories] == [
        "VSA-2024-0011",
        "VSA-2024-0012",
        "VSA-2024-0013",
        "VSA-2024-0014",
        "VSA-2024-0015",
    ]
    spring = next(
        item
        for item in advisories
        if item.source_uid == "VSA-2024-0014"
    )
    assert spring.severity == Severity.CRITICAL
    assert spring.packages[0].purl == (
        "pkg:maven/org.springframework/spring-beans"
    )


def test_vendor_csv_multi_range_and_source_scoped_identity(fixture_paths):
    advisories = get_importer("vendor_csv").load(
        fixture_paths["vendor_csv"]
    )
    urllib3 = next(
        item
        for item in advisories
        if item.source_uid == "VSA-2024-0012"
    )
    assert len(urllib3.packages[0].ranges) == 2
    assert urllib3.references[0].kind == "ADVISORY"

    no_cve = next(
        item
        for item in advisories
        if item.source_uid == "VSA-2024-0013"
    )
    assert no_cve.cve_id is None
    assert no_cve.canonical_key == ("VENDOR_CSV", "VSA-2024-0013")
    assert len(no_cve.references) == 2
