"""修复时限策略使用的领域枚举。"""

from __future__ import annotations

from enum import StrEnum


class Reachability(StrEnum):
    """漏洞资产从企业外部可达的程度。"""

    INTERNET = "internet"
    INTERNAL = "internal"
    ISOLATED = "isolated"


class Exposure(StrEnum):
    """资产暴露面。"""

    PUBLIC_SERVICE = "public_service"
    EMPLOYEE_FACING = "employee_facing"
    RESTRICTED = "restricted"


class DataLevel(StrEnum):
    """资产承载数据的敏感等级（数字越大越敏感）。"""

    PUBLIC = "public"
    INTERNAL = "internal"
    CONFIDENTIAL = "confidential"
    RESTRICTED = "restricted"


class ExceptionRequirement(StrEnum):
    """规则对“现有例外”的匹配要求。"""

    ANY = "any"
    REQUIRED = "required"
    FORBIDDEN = "forbidden"


DATA_LEVEL_ORDER: dict[DataLevel, int] = {
    DataLevel.PUBLIC: 0,
    DataLevel.INTERNAL: 1,
    DataLevel.CONFIDENTIAL: 2,
    DataLevel.RESTRICTED: 3,
}
