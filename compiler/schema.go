package compiler

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// Schema type names supported by the rule engine.
const (
	TypeNumber  = "number"
	TypeString  = "string"
	TypeBool    = "bool"
	TypeUnknown = "unknown"
)

var validTypes = map[string]bool{
	TypeNumber: true,
	TypeString: true,
	TypeBool:   true,
}

// Field describes one event field and its declared type.
type Field struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

// Schema is the event contract referenced by a rule through its uses clause.
type Schema struct {
	Name   string  `json:"name"`
	Fields []Field `json:"fields"`
}

// Lookup returns the field declaration and whether it exists.
func (s *Schema) Lookup(name string) (Field, bool) {
	for _, field := range s.Fields {
		if field.Name == name {
			return field, true
		}
	}
	return Field{}, false
}

// LoadSchema reads and validates one JSON schema file.
func LoadSchema(path string) (*Schema, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read schema %q: %w", path, err)
	}
	var schema Schema
	if err := json.Unmarshal(data, &schema); err != nil {
		return nil, fmt.Errorf("parse schema %q: %w", path, err)
	}
	if schema.Name == "" {
		return nil, fmt.Errorf("schema %q is missing a name", path)
	}
	seen := map[string]bool{}
	for _, field := range schema.Fields {
		if field.Name == "" {
			return nil, fmt.Errorf("schema %q contains a field without a name", path)
		}
		if seen[field.Name] {
			return nil, fmt.Errorf("schema %q declares duplicate field %q", path, field.Name)
		}
		seen[field.Name] = true
		if !validTypes[field.Type] {
			return nil, fmt.Errorf("schema %q field %q has unsupported type %q", path, field.Name, field.Type)
		}
	}
	return &schema, nil
}

// LoadSchemas loads every *.json file in dir into a lookup keyed by schema name.
func LoadSchemas(dir string) (map[string]*Schema, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read schema directory %q: %w", dir, err)
	}
	schemas := map[string]*Schema{}
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		schema, err := LoadSchema(filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, err
		}
		if _, exists := schemas[schema.Name]; exists {
			return nil, fmt.Errorf("schema name %q is defined more than once", schema.Name)
		}
		schemas[schema.Name] = schema
	}
	return schemas, nil
}
