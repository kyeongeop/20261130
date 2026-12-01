package compiler

import (
	"fmt"

	"ruleplatform/artifact"
	"ruleplatform/dsl"
	"ruleplatform/store"
)

// Result is everything a save or one-shot compilation produced.
type Result struct {
	Rule        *dsl.Rule
	Diagnostics Diagnostics
	Artifact    *artifact.Artifact
}

// Successful reports whether the rule can be published to the runtime.
func (r *Result) Successful() bool {
	return !r.Diagnostics.HasErrors() && r.Artifact != nil
}

// Compile validates source against one schema without touching storage.
func Compile(source string, schema *Schema) *Result {
	result := &Result{Diagnostics: Diagnostics{}}
	rule, parseErrors := dsl.Parse(source)
	result.Rule = rule
	for _, parseErr := range parseErrors {
		result.Diagnostics.add(CodeSyntax, SeverityError, parseErr.Pos.Line,
			parseErr.Pos.Col, "%s", parseErr.Message)
	}
	if len(parseErrors) > 0 {
		return result
	}
	if rule.Name == "" {
		result.Diagnostics.add(CodeSyntax, SeverityError, rule.Pos.Line, rule.Pos.Col,
			"rule must declare a name")
	}
	selected := schema
	if rule.Schema != "" {
		// The caller resolves named schemas; a mismatch is reported there.
		if schema == nil || schema.Name != rule.Schema {
			result.Diagnostics.add(CodeSchema, SeverityError, rule.Pos.Line, rule.Pos.Col,
				"rule references schema %q but it was not found", rule.Schema)
			return result
		}
	}
	if selected == nil {
		result.Diagnostics.add(CodeSchema, SeverityError, rule.Pos.Line, rule.Pos.Col,
			"no event schema is available for compilation")
		return result
	}
	if len(rule.When) == 0 {
		result.Diagnostics.add(CodeSyntax, SeverityError, rule.Pos.Line, rule.Pos.Col,
			"rule must contain at least one when branch")
	}
	for index := range rule.When {
		branch := &rule.When[index]
		if len(branch.Body) == 0 {
			result.Diagnostics.add(CodeSyntax, SeverityError, branch.Pos.Line, branch.Pos.Col,
				"when branch must contain at least one statement")
		}
	}
	result.Diagnostics = append(result.Diagnostics, Check(rule, selected)...)
	result.Diagnostics = append(result.Diagnostics, CheckReachability(rule)...)
	if !result.Diagnostics.HasErrors() {
		result.Artifact = artifact.Lower(rule, 0)
	}
	return result
}

// Save compiles source and, only on success, publishes a new runnable
// artifact. The draft is written regardless of outcome, and the previous
// runnable artifact is never overwritten by a failed compilation.
func Save(source string, schemas map[string]*Schema, storage *store.Store) (*Result, error) {
	draftErr := storage.SaveDraft(source)
	if draftErr != nil {
		return nil, fmt.Errorf("save draft: %w", draftErr)
	}
	schema := ChooseSchema(source, schemas)
	result := Compile(source, schema)
	if !result.Successful() {
		return result, nil
	}
	version, err := storage.NextVersion()
	if err != nil {
		return result, fmt.Errorf("read storage version: %w", err)
	}
	result.Artifact.Version = version
	if err := storage.CommitArtifact(result.Artifact); err != nil {
		return result, fmt.Errorf("publish artifact: %w", err)
	}
	return result, nil
}

// ChooseSchema resolves the optional uses clause without requiring callers
// to parse the rule twice. When the rule names no schema, the first schema
// available in the directory is used.
func ChooseSchema(source string, schemas map[string]*Schema) *Schema {
	rule, parseErrors := dsl.Parse(source)
	if len(parseErrors) > 0 || rule == nil {
		for _, schema := range schemas {
			return schema
		}
		return nil
	}
	if rule.Schema != "" {
		return schemas[rule.Schema]
	}
	for _, schema := range schemas {
		return schema
	}
	return nil
}
