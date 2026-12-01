from __future__ import annotations

import re
from typing import Literal

Comparator = Literal["auto", "debian", "rpm", "semver", "generic"]


def _debian_order(character: str | None) -> int:
    if character == "~":
        return -1
    if character is None:
        return 0
    if character.isdigit():
        return 0
    if character.isalpha():
        return ord(character)
    return ord(character) + 256


def _debian_part_compare(left: str, right: str) -> int:
    while left or right:
        first_difference = 0
        while (left and not left[0].isdigit()) or (right and not right[0].isdigit()):
            left_order = _debian_order(left[0]) if left and not left[0].isdigit() else 0
            right_order = _debian_order(right[0]) if right and not right[0].isdigit() else 0
            if left_order != right_order:
                return -1 if left_order < right_order else 1
            if left and not left[0].isdigit():
                left = left[1:]
            if right and not right[0].isdigit():
                right = right[1:]

        left = left.lstrip("0")
        right = right.lstrip("0")
        while left and left[0].isdigit() and right and right[0].isdigit():
            if first_difference == 0 and left[0] != right[0]:
                first_difference = -1 if left[0] < right[0] else 1
            left = left[1:]
            right = right[1:]
        if left and left[0].isdigit():
            return 1
        if right and right[0].isdigit():
            return -1
        if first_difference:
            return first_difference
    return 0


def _split_epoch(version: str) -> tuple[int, str]:
    match = re.match(r"^(\d+):(.*)$", version)
    if match:
        return int(match.group(1)), match.group(2)
    return 0, version


def _split_release(version: str) -> tuple[str, str]:
    if "-" not in version:
        return version, "0"
    name, release = version.rsplit("-", 1)
    return name, release


def compare_debian(left: str, right: str) -> int:
    left_epoch, left_version = _split_epoch(left.strip())
    right_epoch, right_version = _split_epoch(right.strip())
    if left_epoch != right_epoch:
        return -1 if left_epoch < right_epoch else 1

    left_upstream, left_revision = _split_release(left_version)
    right_upstream, right_revision = _split_release(right_version)

    upstream_result = _debian_part_compare(left_upstream, right_upstream)
    if upstream_result:
        return upstream_result
    return _debian_part_compare(left_revision, right_revision)


def _rpm_tokens(version: str) -> list[str]:
    return [token for token in re.split(r"([.~^_-])", version) if token]


def _rpm_token_value(token: str) -> tuple[int, int | str]:
    if token == "~":
        return (0, "")
    if token == "^":
        return (2, "")
    if token.isdigit():
        return (1, int(token))
    return (1, token)


def _compare_rpm_text(left: str, right: str) -> int:
    left_parts = _rpm_tokens(left)
    right_parts = _rpm_tokens(right)
    index = 0
    while index < len(left_parts) or index < len(right_parts):
        left_token = left_parts[index] if index < len(left_parts) else ""
        right_token = right_parts[index] if index < len(right_parts) else ""
        if left_token == right_token:
            index += 1
            continue
        if left_token in {"~", "^"} or right_token in {"~", "^"}:
            left_rank = 0 if left_token == "~" else 2 if left_token == "^" else 1
            right_rank = 0 if right_token == "~" else 2 if right_token == "^" else 1
            if left_rank != right_rank:
                return -1 if left_rank < right_rank else 1
        left_value = _rpm_token_value(left_token)
        right_value = _rpm_token_value(right_token)
        if left_value == right_value:
            index += 1
            continue
        if isinstance(left_value[1], int) and isinstance(right_value[1], int):
            return -1 if left_value[1] < right_value[1] else 1
        if isinstance(left_value[1], int):
            return 1
        if isinstance(right_value[1], int):
            return -1
        return -1 if left_value[1] < right_value[1] else 1
    return 0


def compare_rpm(left: str, right: str) -> int:
    left_epoch, left_version = _split_epoch(left.strip())
    right_epoch, right_version = _split_epoch(right.strip())
    if left_epoch != right_epoch:
        return -1 if left_epoch < right_epoch else 1

    left_name, left_release = _split_release(left_version)
    right_name, right_release = _split_release(right_version)
    if left_release == "0" and "-" not in left_version:
        left_release = ""
    if right_release == "0" and "-" not in right_version:
        right_release = ""

    name_result = _compare_rpm_text(left_name, right_name)
    if name_result:
        return name_result
    if left_release and right_release:
        return _compare_rpm_text(left_release, right_release)
    if left_release:
        return 1
    if right_release:
        return -1
    return 0


def _semver_parts(version: str) -> tuple[int, int, int, list[str]] | None:
    match = re.fullmatch(
        r"v?(\d+)(?:\.(\d+))?(?:\.(\d+))?(?:-([0-9A-Za-z.-]+))?(?:\+[0-9A-Za-z.-]+)?",
        version.strip(),
    )
    if not match:
        return None
    prerelease = match.group(4).split(".") if match.group(4) else []
    return (
        int(match.group(1)),
        int(match.group(2) or 0),
        int(match.group(3) or 0),
        prerelease,
    )


def compare_semver(left: str, right: str) -> int:
    left_parts = _semver_parts(left)
    right_parts = _semver_parts(right)
    if left_parts is None or right_parts is None:
        return compare_generic(left, right)
    for left_part, right_part in zip(left_parts[:3], right_parts[:3]):
        if left_part != right_part:
            return -1 if left_part < right_part else 1

    left_pre = left_parts[3]
    right_pre = right_parts[3]
    if not left_pre and not right_pre:
        return 0
    if not left_pre:
        return 1
    if not right_pre:
        return -1
    for index in range(max(len(left_pre), len(right_pre))):
        if index >= len(left_pre):
            return -1
        if index >= len(right_pre):
            return 1
        left_token = left_pre[index]
        right_token = right_pre[index]
        if left_token == right_token:
            continue
        left_numeric = left_token.isdigit()
        right_numeric = right_token.isdigit()
        if left_numeric and right_numeric:
            return -1 if int(left_token) < int(right_token) else 1
        if left_numeric:
            return -1
        if right_numeric:
            return 1
        return -1 if left_token < right_token else 1
    return 0


def compare_generic(left: str, right: str) -> int:
    left_tokens = re.findall(r"\d+|[A-Za-z]+|[^A-Za-z\d]+", left.strip().lower())
    right_tokens = re.findall(r"\d+|[A-Za-z]+|[^A-Za-z\d]+", right.strip().lower())
    for index in range(max(len(left_tokens), len(right_tokens))):
        if index >= len(left_tokens):
            return -1
        if index >= len(right_tokens):
            return 1
        left_token = left_tokens[index]
        right_token = right_tokens[index]
        if left_token == right_token:
            continue
        if left_token.isdigit() and right_token.isdigit():
            return -1 if int(left_token) < int(right_token) else 1
        return -1 if left_token < right_token else 1
    return 0


def compare_versions(
    left: str,
    right: str,
    comparator: Comparator = "auto",
    distro: str = "",
) -> int:
    selected = comparator
    if selected == "auto":
        distro_key = distro.lower()
        if any(name in distro_key for name in ("debian", "ubuntu", "kali", "raspbian")):
            selected = "debian"
        elif any(
            name in distro_key
            for name in ("rhel", "red hat", "centos", "fedora", "rocky", "alma", "suse", "opensuse")
        ):
            selected = "rpm"
        elif _semver_parts(left) is not None and _semver_parts(right) is not None:
            selected = "semver"
        else:
            selected = "generic"

    comparators = {
        "debian": compare_debian,
        "rpm": compare_rpm,
        "semver": compare_semver,
        "generic": compare_generic,
    }
    result = comparators[selected](left, right)
    return -1 if result < 0 else 1 if result > 0 else 0


def satisfies_operator(comparison: int, operator: str) -> bool:
    return {
        ">": comparison > 0,
        ">=": comparison >= 0,
        "<": comparison < 0,
        "<=": comparison <= 0,
        "==": comparison == 0,
        "!=": comparison != 0,
    }[operator]

