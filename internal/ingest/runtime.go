package ingest

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"secretrotation/internal/derive"
	"secretrotation/internal/model"
)

// ParseRuntime parses JSONL runtime logs. Blank lines are ignored and each
// non-empty line must be one RuntimeRecord.
func ParseRuntime(data []byte) ([]RuntimeRecord, []model.Evidence, error) {
	var records []RuntimeRecord
	var evidence []model.Evidence
	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var rec RuntimeRecord
		if err := json.Unmarshal(line, &rec); err != nil {
			return records, nil, fmt.Errorf("runtime line %d: %w", lineNo, err)
		}
		if rec.Service == "" {
			return records, nil, fmt.Errorf("runtime line %d: missing service", lineNo)
		}
		records = append(records, rec)
		evidence = append(evidence, runtimeEvidence(rec))
	}
	if err := scanner.Err(); err != nil {
		return records, nil, err
	}
	return records, evidence, nil
}

func runtimeEvidence(rec RuntimeRecord) model.Evidence {
	origin := rec.Origin
	if origin == "" {
		origin = "runtime-log"
	}
	usage, known := runtimeUsage(rec.Action)
	ev := model.Evidence{
		ID:         derive.RandomID(),
		Source:     model.SourceRuntime,
		Origin:     origin,
		ObservedAt: rec.ObservedAt,
		Service:    rec.Service,
		Secret:     rec.Secret,
		Action:     rec.Action,
		Usage:      usage,
		Note:       rec.Note,
		Raw:        rawEntry(rec),
	}
	if !known || rec.Unknown || rec.Secret == "" {
		ev.Usage = ""
		ev.Note = joinNote(ev.Note, "dependency information missing")
	}
	switch usage {
	case model.UsageCache:
		if rec.Cache != nil {
			ev.Cache = rec.Cache
		} else {
			ev.Cache = &model.CacheInfo{}
		}
	case model.UsageDerived:
		if rec.Derive != nil {
			ev.Derivation = buildDerivation(rec.Service, rec.Secret, rec.Derive)
		}
	}
	if rec.Secret != "" {
		ev.Fingerprint = derive.HMACFingerprint([]byte(rec.Secret), rec.Service+":"+string(ev.Source))
	}
	return ev
}

func runtimeUsage(action string) (model.UsageKind, bool) {
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "secret_read", "read", "fetch", "secret_fetch":
		return model.UsageDirect, true
	case "cache_hit", "cache_refresh", "cache_write", "secret_cache":
		return model.UsageCache, true
	case "derive", "kdf", "secret_derive":
		return model.UsageDerived, true
	case "", "unknown", "unknown_dependency", "unclassified":
		return "", false
	default:
		return "", false
	}
}

func joinNote(existing, addition string) string {
	if existing == "" {
		return addition
	}
	return existing + "; " + addition
}
