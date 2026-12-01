from __future__ import annotations

import pytest

from app.versions import compare_debian, compare_rpm, compare_semver, compare_versions


@pytest.mark.parametrize(
    ("left", "right", "expected"),
    [
        ("1.2.3-1", "1.2.3-2", -1),
        ("1.2.3-2", "1.2.3-1", 1),
        ("1.2.3-1", "1.2.3-1", 0),
        ("1:1.0-1", "2.0-1", 1),
        ("1.2.3-1~deb12u1", "1.2.3-1", -1),
        ("1.2.3-1+deb12u2", "1.2.3-1", 1),
    ],
)
def test_debian_version_ordering(left: str, right: str, expected: int) -> None:
    assert compare_debian(left, right) == expected


@pytest.mark.parametrize(
    ("left", "right", "expected"),
    [
        ("1.2.3-1.el9", "1.2.4-1.el9", -1),
        ("1.2.3-1.el9", "1.2.3-1.el9", 0),
        ("1.2.3-2.el9", "1.2.3-1.el9", 1),
        ("1:1.0-1", "2.0-1", 1),
    ],
)
def test_rpm_version_ordering(left: str, right: str, expected: int) -> None:
    assert compare_rpm(left, right) == expected


def test_semver_prerelease_is_before_release() -> None:
    assert compare_semver("2.0.0-rc.1", "2.0.0") == -1
    assert compare_semver("2.0.0", "2.0.0") == 0


def test_auto_comparator_uses_distro() -> None:
    assert compare_versions("1.2.3-1~deb12u1", "1.2.3-1", distro="debian") == -1
    assert compare_versions("1.2.3-1.el9", "1.2.4-1.el9", distro="rhel") == -1

