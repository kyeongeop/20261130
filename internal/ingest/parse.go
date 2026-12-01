package ingest

import (
	"bytes"
	"encoding/json"
	"fmt"

	"secretrotation/internal/derive"
	"secretrotation/internal/model"
)

// ParseConfig normalizes a configuration snapshot document.
func ParseConfig(data []byte) (ConfigFile, []model.Evidence, error) {
	var doc ConfigFile
	if err := json.Unmarshal(data, &doc); err != nil {
		return doc, nil, fmt.Errorf("config: %w", err)
	}
	if doc.Origin == "" {
		doc.Origin = "config-upload"
	}
	evidence := make([]model.Evidence, 0, len(doc.Entries))
	for _, entry := range doc.Entries {
		if entry.Service == "" {
			return doc, nil, fmt.Errorf("config entry missing service")
		}
		usage, err := usageFromAccess(entry.Access)
		if err != nil {
			return doc, nil, err
		}
		ev := model.Evidence{
			ID:         derive.RandomID(),
			Source:     model.SourceConfig,
			Origin:     doc.Origin,
			ObservedAt: doc.ObservedAt,
			Service:    entry.Service,
			Secret:     entry.Secret,
			Action:     "config:" + entry.Access,
			Usage:      usage,
			Note:       entry.Note,
			Raw:        rawEntry(entry),
		}
		if usage == model.UsageCache {
			ev.Cache = &model.CacheInfo{TTLSeconds: entry.CacheTTL, RefreshMode: entry.Refresh}
		}
		if entry.Derive != nil {
			ev.Usage = model.UsageDerived
			ev.Derivation = buildDerivation(entry.Service, entry.Secret, entry.Derive)
		}
		if ev.Secret != "" {
			ev.Fingerprint = derive.HMACFingerprint([]byte(ev.Secret), ev.Service+":"+string(ev.Source))
		}
		evidence = append(evidence, ev)
	}
	return doc, evidence, nil
}

// ParseDeployment normalizes a deployment manifest document.
func ParseDeployment(data []byte) (DeploymentFile, []model.Evidence, error) {
	var doc DeploymentFile
	if err := json.Unmarshal(data, &doc); err != nil {
		return doc, nil, fmt.Errorf("deployment: %w", err)
	}
	if doc.Origin == "" {
		doc.Origin = "deployment-upload"
	}
	var evidence []model.Evidence
	for _, svc := range doc.Services {
		if svc.Service == "" {
			return doc, nil, fmt.Errorf("deployment entry missing service")
		}
		for _, ref := range svc.EnvSecrets {
			evidence = append(evidence, deploymentEvidence(doc, svc, ref.Name, "env:"+ref.Target))
		}
		for _, ref := range svc.VolumeSecrets {
			evidence = append(evidence, deploymentEvidence(doc, svc, ref.Name, "volume:"+ref.Path))
		}
	}
	return doc, evidence, nil
}

func deploymentEvidence(doc DeploymentFile, svc DeploymentEntry, secret, action string) model.Evidence {
	usage := model.UsageDirect
	var cache *model.CacheInfo
	var derivation *model.DerivationInfo
	if svc.Cache != nil {
		usage = model.UsageCache
		cache = svc.Cache
	}
	if svc.Derive != nil {
		usage = model.UsageDerived
		derivation = buildDerivation(svc.Service, secret, svc.Derive)
	}
	ev := model.Evidence{
		ID:         derive.RandomID(),
		Source:     model.SourceDeployment,
		Origin:     doc.Origin,
		ObservedAt: doc.ObservedAt,
		Service:    svc.Service,
		Secret:     secret,
		Action:     action,
		Usage:      usage,
		Cache:      cache,
		Derivation: derivation,
		Note:       svc.Note,
		Raw:        rawEntry(svc),
	}
	if secret != "" {
		ev.Fingerprint = derive.HMACFingerprint([]byte(secret), svc.Service+":"+string(ev.Source))
	}
	return ev
}

func buildDerivation(service, parent string, spec *DeriveSpec) *model.DerivationInfo {
	info := &model.DerivationInfo{
		Algorithm:   spec.Algorithm,
		Info:        spec.Info,
		Salt:        spec.Salt,
		Length:      spec.Length,
		DerivedFrom: parent,
		ChildSecret: spec.Child,
	}
	if info.Algorithm == "" {
		info.Algorithm = "HKDF-SHA256"
	}
	material, err := derive.HKDFSHA256([]byte(parent), []byte(spec.Salt), []byte(spec.Info), spec.Length)
	if err == nil {
		info.Fingerprint = derive.Fingerprint(material)
	}
	return info
}

func rawEntry(v any) json.RawMessage {
	data, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	return bytes.TrimSpace(data)
}
