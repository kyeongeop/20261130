package offline

import (
	"errors"
	"fmt"
	"strings"
)

var ErrInvalidPackage = errors.New("offline package validation failed")

type DeploymentMode string

const (
	ModeInstall  DeploymentMode = "install"
	ModeTrial    DeploymentMode = "trial"
	ModeRejected DeploymentMode = "rejected"
)

type CheckStatus string

const (
	CheckPassed  CheckStatus = "passed"
	CheckWarning CheckStatus = "warning"
	CheckFailed  CheckStatus = "failed"
	CheckSkipped CheckStatus = "skipped"
)

const (
	CheckManifestSchema     = "manifest.schema"
	CheckPackageID          = "package.id"
	CheckEngineRequirement  = "engine.requirement"
	CheckRulesStructure     = "rules.structure"
	CheckRuleRegexp         = "rules.regexp"
	CheckVariablesUnique    = "variables.unique"
	CheckVariableReferences = "variables.references"
	CheckDependencyVersions = "dependencies.versions"
	CheckChecklist          = "checklist.required"
)

type Issue struct {
	Code    string `json:"code"`
	Field   string `json:"field,omitempty"`
	Message string `json:"message"`
}

type ValidationCheck struct {
	ID      string      `json:"id"`
	Status  CheckStatus `json:"status"`
	Message string      `json:"message,omitempty"`
}

type ValidationReport struct {
	Valid       bool              `json:"valid"`
	Installable bool              `json:"installable"`
	TrialOnly   bool              `json:"trial_only"`
	Mode        DeploymentMode    `json:"mode"`
	Checks      []ValidationCheck `json:"checks"`
	Errors      []Issue           `json:"errors"`
	Warnings    []Issue           `json:"warnings"`
}

func (r ValidationReport) Summary() string {
	if r.Valid {
		if r.TrialOnly {
			return "package is valid but trial-only"
		}
		return "package is valid and installable"
	}
	if len(r.Errors) == 0 {
		return "package is invalid"
	}
	const maxMessages = 3
	messages := make([]string, 0, maxMessages)
	for i, issue := range r.Errors {
		if i == maxMessages {
			messages = append(messages, fmt.Sprintf("and %d more error(s)", len(r.Errors)-maxMessages))
			break
		}
		messages = append(messages, issue.Message)
	}
	return strings.Join(messages, "; ")
}

type reportBuilder struct {
	report    ValidationReport
	trialOnly bool
}

func (b *reportBuilder) error(code, field, message string) {
	b.report.Errors = append(b.report.Errors, Issue{Code: code, Field: field, Message: message})
}

func (b *reportBuilder) warning(code, field, message string) {
	b.report.Warnings = append(b.report.Warnings, Issue{Code: code, Field: field, Message: message})
}

func (b *reportBuilder) conclude(id, passedMessage string, errorsBefore, warningsBefore int) {
	status := CheckPassed
	message := passedMessage
	switch {
	case len(b.report.Errors) > errorsBefore:
		status = CheckFailed
		message = lastMessage(b.report.Errors, errorsBefore)
	case len(b.report.Warnings) > warningsBefore:
		status = CheckWarning
		message = lastMessage(b.report.Warnings, warningsBefore)
	}
	b.report.Checks = append(b.report.Checks, ValidationCheck{ID: id, Status: status, Message: message})
}

func lastMessage(issues []Issue, start int) string {
	if len(issues) <= start {
		return ""
	}
	return issues[len(issues)-1].Message
}

func (b *reportBuilder) finish() ValidationReport {
	b.report.TrialOnly = b.trialOnly
	b.report.Valid = len(b.report.Errors) == 0
	b.report.Installable = b.report.Valid && !b.report.TrialOnly
	switch {
	case !b.report.Valid:
		b.report.Mode = ModeRejected
	case b.report.TrialOnly:
		b.report.Mode = ModeTrial
	default:
		b.report.Mode = ModeInstall
	}
	return b.report
}
