package offline

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	packageIDPattern         = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
	variableNamePattern      = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]{0,127}$`)
	variableReferencePattern = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_.-]*)\}`)
)

// ValidateManifest performs all receiver-side checks and compares the
// declared engine requirement with the installed engine version.
func ValidateManifest(m *Manifest, installedEngineVersion string) ValidationReport {
	return validateManifest(m, installedEngineVersion, true)
}

// ValidateStructure performs package checks without requiring a local engine
// version. It is intended for package creation and CI validation.
func ValidateStructure(m *Manifest) ValidationReport {
	return validateManifest(m, "", false)
}

// Validate is a convenience alias for receiver-side validation.
func Validate(m *Manifest, installedEngineVersion string) ValidationReport {
	return ValidateManifest(m, installedEngineVersion)
}

func ValidatePackage(path, installedEngineVersion string) (ValidationReport, error) {
	m, err := LoadPackage(path)
	if err != nil {
		return ValidationReport{Mode: ModeRejected}, err
	}
	return ValidateManifest(m, installedEngineVersion), nil
}

func validateManifest(m *Manifest, installedEngineVersion string, checkRuntime bool) ValidationReport {
	b := &reportBuilder{}
	if m == nil {
		b.error("manifest.missing", "", "manifest is missing")
		return b.finish()
	}

	validateSchema(b, m)
	validatePackageID(b, m)
	validateChecklist(b, m)
	validateEngine(b, m, installedEngineVersion, checkRuntime)
	validateRules(b, m)
	validateRulePatterns(b, m)
	validateVariables(b, m)
	validateVariableReferences(b, m)
	validateDependencies(b, m)

	return b.finish()
}

func validateSchema(b *reportBuilder, m *Manifest) {
	errorsBefore, warningsBefore := len(b.report.Errors), len(b.report.Warnings)
	switch {
	case m.SchemaVersion == "":
		b.error("schema.missing", "schema_version", "schema_version is required")
	case m.SchemaVersion != SchemaVersion:
		b.error("schema.unsupported", "schema_version",
			fmt.Sprintf("unsupported schema_version %q; receiver supports %s", m.SchemaVersion, SchemaVersion))
	}
	b.conclude(CheckManifestSchema, "schema version supported", errorsBefore, warningsBefore)
}

func validatePackageID(b *reportBuilder, m *Manifest) {
	errorsBefore, warningsBefore := len(b.report.Errors), len(b.report.Warnings)
	switch {
	case m.PackageID == "":
		b.error("package_id.missing", "package_id", "package_id is required")
	case !packageIDPattern.MatchString(m.PackageID):
		b.error("package_id.invalid", "package_id",
			"package_id must contain only letters, digits, dot, underscore, or hyphen")
	}
	b.conclude(CheckPackageID, "package identifier is valid", errorsBefore, warningsBefore)
}

func validateChecklist(b *reportBuilder, m *Manifest) {
	errorsBefore, warningsBefore := len(b.report.Errors), len(b.report.Warnings)
	if m.ValidationChecklist == nil {
		b.error("checklist.missing", "validation_checklist", "validation_checklist is required")
		b.conclude(CheckChecklist, "", errorsBefore, warningsBefore)
		return
	}

	known := make(map[string]bool)
	for _, item := range DefaultChecklist() {
		known[item.ID] = true
	}
	declared := make(map[string]ChecklistItem, len(m.ValidationChecklist))
	for _, item := range m.ValidationChecklist {
		if item.ID == "" {
			b.error("checklist.invalid_id", "validation_checklist", "checklist item id is required")
			continue
		}
		if _, exists := declared[item.ID]; exists {
			b.error("checklist.duplicate", "validation_checklist",
				fmt.Sprintf("checklist item %q is declared more than once", item.ID))
			continue
		}
		declared[item.ID] = item
		if item.Required && !known[item.ID] {
			b.error("checklist.unknown_required", "validation_checklist",
				fmt.Sprintf("required check %q is not supported by this receiver", item.ID))
		}
	}
	for _, required := range DefaultChecklist() {
		item, exists := declared[required.ID]
		switch {
		case !exists:
			b.error("checklist.missing_required", "validation_checklist",
				fmt.Sprintf("required check %q is missing", required.ID))
		case !item.Required:
			b.error("checklist.required_flag", "validation_checklist",
				fmt.Sprintf("baseline check %q must be declared required", required.ID))
		}
	}
	b.conclude(CheckChecklist, "required checklist entries are declared", errorsBefore, warningsBefore)
}

func validateEngine(b *reportBuilder, m *Manifest, actual string, checkRuntime bool) {
	errorsBefore, warningsBefore := len(b.report.Errors), len(b.report.Warnings)
	requirement := m.Engine
	if requirement.Name == "" {
		b.error("engine.name_missing", "engine.name", "engine name is required")
	} else if !packageIDPattern.MatchString(requirement.Name) {
		b.error("engine.name_invalid", "engine.name", "engine name contains unsupported characters")
	}

	if requirement.MinVersion == "" {
		b.trialOnly = true
		b.warning("engine.version_missing", "engine.min_version",
			"engine minimum version is missing; package is limited to trial run")
	} else if _, err := parseVersion(requirement.MinVersion); err != nil {
		b.error("engine.min_version_invalid", "engine.min_version", err.Error())
	}
	if requirement.MaxVersion != "" {
		if _, err := parseVersion(requirement.MaxVersion); err != nil {
			b.error("engine.max_version_invalid", "engine.max_version", err.Error())
		}
	}
	if requirement.MinVersion != "" && requirement.MaxVersion != "" {
		minVersion, minErr := parseVersion(requirement.MinVersion)
		maxVersion, maxErr := parseVersion(requirement.MaxVersion)
		if minErr == nil && maxErr == nil && compareParsedVersions(minVersion, maxVersion) > 0 {
			b.error("engine.range_invalid", "engine",
				"engine min_version must not be greater than max_version")
		}
	}

	if checkRuntime && requirement.MinVersion != "" {
		switch {
		case actual == "":
			b.error("engine.version_unverified", "engine_version",
				"installed engine version is required to validate engine compatibility")
		default:
			compatible, err := engineVersionSatisfied(actual, requirement)
			switch {
			case err != nil:
				b.error("engine.version_invalid", "engine_version", err.Error())
			case !compatible:
				b.error("engine.version_incompatible", "engine_version",
					fmt.Sprintf("installed engine version %s does not satisfy requirement", actual))
			}
		}
	}
	b.conclude(CheckEngineRequirement, "engine version requirement is valid", errorsBefore, warningsBefore)
}

func validateRules(b *reportBuilder, m *Manifest) {
	errorsBefore, warningsBefore := len(b.report.Errors), len(b.report.Warnings)
	if m.Rules == nil {
		b.error("rules.missing", "rules", "rules are required")
		b.conclude(CheckRulesStructure, "", errorsBefore, warningsBefore)
		return
	}
	if len(m.Rules) == 0 {
		b.error("rules.empty", "rules", "at least one rule is required")
	}
	seen := make(map[string]bool, len(m.Rules))
	for i, rule := range m.Rules {
		field := fmt.Sprintf("rules[%d]", i)
		switch {
		case rule.ID == "":
			b.error("rule.id_missing", field+".id", "rule id is required")
		case !packageIDPattern.MatchString(rule.ID):
			b.error("rule.id_invalid", field+".id", "rule id contains unsupported characters")
		case seen[rule.ID]:
			b.error("rule.id_duplicate", field+".id", fmt.Sprintf("duplicate rule id %q", rule.ID))
		}
		seen[rule.ID] = true
		switch {
		case rule.Version == "":
			b.error("rule.version_missing", field+".version", "rule version is required")
		default:
			if _, err := parseVersion(rule.Version); err != nil {
				b.error("rule.version_invalid", field+".version", err.Error())
			}
		}
		if rule.Pattern == "" {
			b.error("rule.pattern_missing", field+".pattern", "rule pattern is required")
		}
	}
	b.conclude(CheckRulesStructure, "rule identifiers and versions are valid", errorsBefore, warningsBefore)
}

func validateRulePatterns(b *reportBuilder, m *Manifest) {
	errorsBefore, warningsBefore := len(b.report.Errors), len(b.report.Warnings)
	for i, rule := range m.Rules {
		field := fmt.Sprintf("rules[%d].pattern", i)
		pattern := variableReferencePattern.ReplaceAllString(rule.Pattern, "variable")
		if _, err := regexp.Compile(pattern); err != nil {
			b.error("rule.regexp_invalid", field,
				fmt.Sprintf("rule %q pattern does not compile: %v", rule.ID, err))
		}
	}
	b.conclude(CheckRuleRegexp, "rule patterns compile with regexp", errorsBefore, warningsBefore)
}

func validateVariableReferences(b *reportBuilder, m *Manifest) {
	errorsBefore, warningsBefore := len(b.report.Errors), len(b.report.Warnings)
	declared := make(map[string]bool, len(m.Variables))
	for _, variable := range m.Variables {
		if variable.Name != "" {
			declared[variable.Name] = true
		}
	}
	for i, rule := range m.Rules {
		field := fmt.Sprintf("rules[%d].pattern", i)
		for _, match := range variableReferencePattern.FindAllStringSubmatch(rule.Pattern, -1) {
			if !declared[match[1]] {
				b.error("rule.variable_undefined", field,
					fmt.Sprintf("rule %q references undeclared variable %q", rule.ID, match[1]))
			}
		}
	}
	b.conclude(CheckVariableReferences, "rule variable references are declared", errorsBefore, warningsBefore)
}

func validateVariables(b *reportBuilder, m *Manifest) {
	errorsBefore, warningsBefore := len(b.report.Errors), len(b.report.Warnings)
	if m.Variables == nil {
		b.error("variables.missing", "variables", "variables are required (use an empty array when none are needed)")
		b.conclude(CheckVariablesUnique, "", errorsBefore, warningsBefore)
		return
	}

	seen := make(map[string]bool, len(m.Variables))
	for i, variable := range m.Variables {
		field := fmt.Sprintf("variables[%d]", i)
		switch {
		case variable.Name == "":
			b.error("variable.name_missing", field+".name", "variable name is required")
		case !variableNamePattern.MatchString(variable.Name):
			b.error("variable.name_invalid", field+".name", "variable name contains unsupported characters")
		case seen[variable.Name]:
			b.error("variable.name_duplicate", field+".name",
				fmt.Sprintf("duplicate variable name %q", variable.Name))
		}
		seen[variable.Name] = true
	}
	b.conclude(CheckVariablesUnique, "variable declarations are unique", errorsBefore, warningsBefore)
}

func validateDependencies(b *reportBuilder, m *Manifest) {
	errorsBefore, warningsBefore := len(b.report.Errors), len(b.report.Warnings)
	if m.Dependencies == nil {
		b.error("dependencies.missing", "dependencies",
			"dependencies are required (use an empty array when none are needed)")
		b.conclude(CheckDependencyVersions, "", errorsBefore, warningsBefore)
		return
	}

	seen := make(map[string]bool, len(m.Dependencies))
	for i, dependency := range m.Dependencies {
		field := fmt.Sprintf("dependencies[%d]", i)
		switch {
		case dependency.Name == "":
			b.error("dependency.name_missing", field+".name", "dependency name is required")
		case !packageIDPattern.MatchString(dependency.Name):
			b.error("dependency.name_invalid", field+".name", "dependency name contains unsupported characters")
		case seen[dependency.Name]:
			b.error("dependency.duplicate", field+".name",
				fmt.Sprintf("duplicate dependency name %q", dependency.Name))
		}
		seen[dependency.Name] = true

		if strings.TrimSpace(dependency.Version) == "" {
			b.trialOnly = true
			b.warning("dependency.version_missing", field+".version",
				fmt.Sprintf("dependency %q has no version; package is limited to trial run", dependency.Name))
			continue
		}
		if _, err := parseVersion(dependency.Version); err != nil {
			b.error("dependency.version_invalid", field+".version", err.Error())
		}
	}
	b.conclude(CheckDependencyVersions, "dependency versions are declared", errorsBefore, warningsBefore)
}
