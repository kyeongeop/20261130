package service

import (
	"errors"
	"io"
	"time"

	"logmasking/internal/bufiojson"
	"logmasking/internal/policy"
	"logmasking/internal/task"
)

var (
	ErrTaskNotFound      = errors.New("service: task not found")
	ErrCrossTenantExport = errors.New("service: cross-tenant export is blocked")
	ErrRetentionExpired  = errors.New("service: data past tenant retention period")
)

type Service struct {
	policies *policy.Store
	tasks    map[string]*task.Task
}

func New(policies *policy.Store) *Service {
	return &Service{policies: policies, tasks: make(map[string]*task.Task)}
}

func (service *Service) CreateTask(id, tenantID string) (*task.Task, error) {
	tenant, err := service.policies.Get(tenantID)
	if err != nil {
		return nil, err
	}
	bound := task.New(id, tenant)
	service.tasks[id] = bound
	return bound, nil
}

func (service *Service) Task(id string) (*task.Task, error) {
	bound, ok := service.tasks[id]
	if !ok {
		return nil, ErrTaskNotFound
	}
	return bound, nil
}

func (service *Service) Ingest(id string, reader io.Reader) (int, error) {
	bound, err := service.Task(id)
	if err != nil {
		return 0, err
	}

	masked := 0
	err = bufiojson.ScanLines(reader, func(line string) error {
		changed, err := bound.AddLine(line)
		if err != nil {
			return err
		}
		if changed {
			masked++
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return masked, nil
}

func (service *Service) Export(tenantID, taskID string, writer io.Writer) error {
	bound, err := service.Task(taskID)
	if err != nil {
		return err
	}
	if bound.TenantID() != tenantID {
		return ErrCrossTenantExport
	}
	return bufiojson.WriteLines(writer, bound.Lines())
}

func (service *Service) WithinRetention(tenantID string, createdAt, now time.Time) error {
	tenant, err := service.policies.Get(tenantID)
	if err != nil {
		return err
	}
	if createdAt.Before(policy.RetentionCutoff(now, tenant.RetentionDays)) {
		return ErrRetentionExpired
	}
	return nil
}
