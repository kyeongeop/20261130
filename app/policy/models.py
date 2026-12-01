"""修复时限策略的请求/响应模型。"""

from __future__ import annotations

from datetime import datetime

from pydantic import BaseModel, Field, field_validator

from app.policy.enums import DataLevel, ExceptionRequirement, Exposure, Reachability


class RuleCondition(BaseModel):
    """单条规则的匹配条件；None 表示该维度不参与匹配。"""

    reachability: Reachability | None = None
    exposure: Exposure | None = None
    min_data_level: DataLevel | None = None
    exception_required: ExceptionRequirement = ExceptionRequirement.ANY


class RuleCreate(BaseModel):
    name: str = Field(min_length=1, max_length=120)
    description: str = ""
    priority: int = Field(ge=0, description="数值越小优先级越高，0 最先匹配")
    deadline_days: int = Field(ge=0, description="命中后给予的修复天数，0 表示立即到期")
    condition: RuleCondition


class RuleUpdate(BaseModel):
    name: str | None = Field(default=None, min_length=1, max_length=120)
    description: str | None = None
    priority: int | None = Field(default=None, ge=0)
    deadline_days: int | None = Field(default=None, ge=0)
    condition: RuleCondition | None = None
    enabled: bool | None = None


class RuleOut(BaseModel):
    id: int
    name: str
    description: str
    priority: int
    deadline_days: int
    condition: RuleCondition
    enabled: bool
    version: int
    created_at: datetime
    updated_at: datetime


class CaseCreate(BaseModel):
    title: str = Field(min_length=1, max_length=200)
    reachability: Reachability
    exposure: Exposure
    data_level: DataLevel
    discovered_at: datetime | None = Field(
        default=None, description="发现时间（UTC）；缺省取服务器当前时间"
    )

    @field_validator("title")
    @classmethod
    def _strip_title(cls, value: str) -> str:
        value = value.strip()
        if not value:
            raise ValueError("title 不能为空")
        return value


class CaseOut(BaseModel):
    id: int
    title: str
    reachability: Reachability
    exposure: Exposure
    data_level: DataLevel
    discovered_at: datetime
    due_at: datetime
    matched_rule_id: int | None
    matched_rule_name: str | None
    matched_rule_version: int | None
    deadline_days: int
    extension_days: int
    applied_exception_ids: list[int]
    fallback_used: bool
    recalculated_at: datetime


class ExceptionCreate(BaseModel):
    case_id: int = Field(ge=1)
    reason: str = Field(min_length=1, max_length=300)
    extension_days: int = Field(ge=0, description="在规则期限基础上延长的天数")
    expires_at: datetime | None = Field(default=None, description="例外失效时间；缺省永不过期")


class ExceptionOut(BaseModel):
    id: int
    case_id: int
    reason: str
    extension_days: int
    expires_at: datetime | None
    created_at: datetime


class EvaluationOut(BaseModel):
    """对一组事实进行试算的结果，不落库。"""

    reachability: Reachability
    exposure: Exposure
    data_level: DataLevel
    has_active_exception: bool
    matched_rule_id: int | None
    matched_rule_name: str | None
    matched_rule_version: int | None
    matched: bool
    fallback_used: bool
    base_deadline_days: int
    extension_days: int
    total_deadline_days: int
    due_at: datetime


class RecalcResult(BaseModel):
    recalculated: int
    changed: int
    policy_version_before: int
    policy_version_after: int
    cases: list[CaseOut]
