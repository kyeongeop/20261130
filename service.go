package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
)

var (
	versionRe  = regexp.MustCompile(`^v(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(-[0-9A-Za-z.-]+)?$`)
	rulePathRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_./-]*\.json$`)
	nodeIDRe   = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.:-]{0,63}$`)
	pkgNameRe  = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
)

var (
	errNotFound      = errors.New("not found")
	errAlreadyExists = errors.New("already exists")
	errBadInput      = errors.New("bad input")
	errConflict      = errors.New("conflict")
)

// fileDigest 计算单个文件内容摘要。
func fileDigest(content string) string {
	sum := sha256.Sum256([]byte(content))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// contentDigest 计算整个版本的内容摘要（按路径排序后串联哈希）。
func contentDigest(files map[string]string) string {
	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	h := sha256.New()
	for _, p := range paths {
		h.Write([]byte(p))
		h.Write([]byte{0})
		h.Write([]byte(fileDigest(files[p])))
		h.Write([]byte{0})
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil))
}

// validateRuleFiles 校验规则文件路径与内容（内容必须是含合法正则的 JSON）。
func validateRuleFiles(files map[string]string) error {
	if len(files) == 0 {
		return fmt.Errorf("%w: 规则包不能为空", errBadInput)
	}
	for path, content := range files {
		if !rulePathRe.MatchString(path) {
			return fmt.Errorf("%w: 非法规则文件路径 %q", errBadInput, path)
		}
		var def RuleDef
		if err := json.Unmarshal([]byte(content), &def); err != nil {
			return fmt.Errorf("%w: 规则 %s 不是合法 JSON: %v", errBadInput, path, err)
		}
		if def.ID == "" || def.Pattern == "" {
			return fmt.Errorf("%w: 规则 %s 缺少 id 或 pattern", errBadInput, path)
		}
		if _, err := regexp.Compile(def.Pattern); err != nil {
			return fmt.Errorf("%w: 规则 %s 的 pattern 无法编译: %v", errBadInput, path, err)
		}
	}
	return nil
}

// diffVersions 生成 from -> to 的变更摘要。
func diffVersions(from, to *Version) ChangeSummary {
	cs := ChangeSummary{ToVersion: to.Version, ToDigest: to.Digest}
	if from != nil {
		cs.FromVersion = from.Version
		cs.FromDigest = from.Digest
	}
	fromFiles := map[string]string{}
	if from != nil {
		fromFiles = from.Files
	}
	for p, content := range to.Files {
		old, ok := fromFiles[p]
		switch {
		case !ok:
			cs.Added = append(cs.Added, p)
		case fileDigest(old) != fileDigest(content):
			cs.Modified = append(cs.Modified, p)
		}
	}
	for p := range fromFiles {
		if _, ok := to.Files[p]; !ok {
			cs.Removed = append(cs.Removed, p)
		}
	}
	sort.Strings(cs.Added)
	sort.Strings(cs.Removed)
	sort.Strings(cs.Modified)
	return cs
}
