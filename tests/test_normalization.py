import pytest

from app.constraints import parse_constraints
from app.cpe import is_real_package, parse_cpe
from app.models import Severity
from app.purl import build_purl, ecosystem_from_cpe, normalize_ecosystem
from app.severity import (
    cvss_v3_score,
    cvss_version_of,
    pick_highest,
    severity_from_label,
    severity_from_score,
)


@pytest.mark.parametrize(
    ("ecosystem", "name", "expected"),
    [
        ("npm", "ws", "pkg:npm/ws"),
        ("npm", "@scope/pkg", "pkg:npm/%40scope/pkg"),
        ("PyPI", "urllib3", "pkg:pypi/urllib3"),
        (
            "Go",
            "github.com/containers/image",
            "pkg:golang/github.com/containers/image",
        ),
        ("RubyGems", "http", "pkg:gem/http"),
        ("Cargo", "old-parser", "pkg:cargo/old-parser"),
    ],
)
def test_build_purl(ecosystem, name, expected):
    assert build_purl(ecosystem, name) == expected


def test_purl_maven_namespace_and_unknown_fallback():
    assert build_purl(
        "Maven", "org.springframework:spring-beans"
    ) == "pkg:maven/org.springframework/spring-beans"
    assert normalize_ecosystem("weirdos") == "WEIRDOS"
    assert build_purl("weirdos", "thing") == "pkg:weirdos/thing"


def test_parse_cpe_and_ecosystem_inference():
    node = parse_cpe(
        "cpe:2.3:a:websockets:ws:8.16.0:*:*:*:*:node.js:*:*"
    )
    python_pkg = parse_cpe(
        "cpe:2.3:a:python:urllib3:2.0.6:*:*:*:*:python:*:*"
    )
    java_pkg = parse_cpe(
        "cpe:2.3:a:apache:log4j-core:2.14.1:*:*:*:*:java:*:*"
    )
    hardware = parse_cpe(
        "cpe:2.3:h:apache:server:*:*:*:*:*:*:*:*"
    )
    assert is_real_package(node) is True
    assert is_real_package(hardware) is False
    assert ecosystem_from_cpe(node) == "npm"
    assert ecosystem_from_cpe(python_pkg) == "pypi"
    assert ecosystem_from_cpe(java_pkg) == "maven"


def test_cvss_v3_vectors():
    assert cvss_v3_score(
        "CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:C/C:H/I:H/A:H"
    ) == 10.0
    assert cvss_v3_score(
        "CVSS:3.1/AV:N/AC:H/PR:H/UI:R/S:U/C:H/I:N/A:N"
    ) == 4.2
    assert cvss_v3_score(
        "CVSS:3.0/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H"
    ) == 9.8
    assert cvss_v3_score("not-a-vector") is None
    assert cvss_v3_score(
        "CVSS:3.1/AV:X/AC:L/PR:N/UI:N/S:U/C:N/I:N/A:N"
    ) is None


def test_severity_bands_labels_and_versions():
    assert severity_from_score(0.0) == Severity.NONE
    assert severity_from_score(3.9) == Severity.LOW
    assert severity_from_score(6.9) == Severity.MEDIUM
    assert severity_from_score(8.9) == Severity.HIGH
    assert severity_from_score(9.0) == Severity.CRITICAL
    assert severity_from_label("高危") == Severity.HIGH
    assert severity_from_label("严重") == Severity.CRITICAL
    assert severity_from_label("  High ") == Severity.HIGH
    assert severity_from_label("unknown-label") == Severity.UNKNOWN
    assert pick_highest(
        [Severity.UNKNOWN, Severity.HIGH, Severity.LOW]
    ) == Severity.HIGH
    assert cvss_version_of(
        "CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H"
    ) == "3.1"
    assert cvss_version_of("AV:N/AC:L/Au:N/C:N/I:N/A:N") == "2.0"


def test_constraints_to_osv_events():
    assert parse_constraints(
        ">=1.26.0,<1.26.18", "pypi"
    ).events == [
        {"introduced": "1.26.0"},
        {"fixed": "1.26.18"},
    ]
    assert parse_constraints(">=1.0,<=2.0", "npm").events == [
        {"introduced": "1.0"},
        {"last_affected": "2.0"},
    ]
    assert parse_constraints("3.2.1", "cargo").events == [
        {"introduced": "3.2.1"},
        {"fixed": "3.2.2"},
    ]
    assert parse_constraints("", "npm").events == [
        {"introduced": "0"}
    ]
