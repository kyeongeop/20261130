package service

import "logmasking/internal/policy"

type FieldSummary struct {
	Field  string `json:"field"`
	Action string `json:"action"`
}

type TenantSummary struct {
	TenantID      string         `json:"tenant_id"`
	RetentionDays int            `json:"retention_days"`
	FieldCount    int            `json:"field_count"`
	Fields        []FieldSummary `json:"fields"`
	TaskCount     int            `json:"task_count"`
	LineCount     int            `json:"line_count"`
	MaskedCount   int            `json:"masked_count"`
}

type Overview struct {
	TenantCount int             `json:"tenant_count"`
	TaskCount   int             `json:"task_count"`
	Tenants     []TenantSummary `json:"tenants"`
}

func (service *Service) AdminOverview() Overview {
	overview := Overview{Tenants: []TenantSummary{}}

	for _, tenant := range service.policies.List() {
		summary := TenantSummary{
			TenantID:      tenant.TenantID,
			RetentionDays: tenant.RetentionDays,
			FieldCount:    len(tenant.Fields),
			Fields:        make([]FieldSummary, 0, len(tenant.Fields)),
		}
		for _, rule := range tenant.Fields {
			summary.Fields = append(summary.Fields, FieldSummary{
				Field:  rule.Field,
				Action: rule.Action,
			})
		}

		for _, bound := range service.tasks {
			if bound.TenantID() != tenant.TenantID {
				continue
			}
			summary.TaskCount++
			summary.LineCount += len(bound.Lines())
			summary.MaskedCount += bound.MaskedCount()
		}

		overview.Tenants = append(overview.Tenants, summary)
	}

	overview.TenantCount = len(overview.Tenants)
	overview.TaskCount = len(service.tasks)
	return overview
}

func (service *Service) Policies() []policy.TenantPolicy {
	return service.policies.List()
}
