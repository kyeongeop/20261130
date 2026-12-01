package main

import (
	"fmt"
	"sort"
	"time"
)

// putVersion 上传一个不可变版本；同版本内容不一致时报冲突。
func (s *Store) putVersion(pkg, ver string, files map[string]string) (*Version, error) {
	if !pkgNameRe.MatchString(pkg) {
		return nil, fmt.Errorf("%w: 非法规则包名 %q", errBadInput, pkg)
	}
	if !versionRe.MatchString(ver) {
		return nil, fmt.Errorf("%w: 非法版本号 %q（需形如 v1.2.3）", errBadInput, ver)
	}
	if err := validateRuleFiles(files); err != nil {
		return nil, err
	}
	v := &Version{
		Package:   pkg,
		Version:   ver,
		Files:     files,
		Digest:    contentDigest(files),
		CreatedAt: time.Now().UTC(),
	}
	err := s.withLock(true, func(st *state) error {
		vs := st.Versions[pkg]
		if vs == nil {
			vs = map[string]*Version{}
			st.Versions[pkg] = vs
		}
		if old, ok := vs[ver]; ok {
			if old.Digest != v.Digest {
				return fmt.Errorf("%w: 版本 %s 已存在且内容摘要不同（%s != %s）",
					errConflict, ver, old.Digest, v.Digest)
			}
			v = old // 幂等重传
			return nil
		}
		vs[ver] = v
		return nil
	})
	return v, err
}

// activeRelease 返回规则包当前生效（最近一次成功或发布中）的发布。
func activeRelease(st *state, pkg string) *Release {
	var best *Release
	for _, r := range st.Releases {
		if r.Package != pkg || r.Status == StatusRolledBack {
			continue
		}
		if best == nil || r.CreatedAt.After(best.CreatedAt) {
			best = r
		}
	}
	return best
}

// createRelease 创建发布；nodes 为空表示全量，否则为灰度到指定节点。
func (s *Store) createRelease(pkg, ver string, nodes []string, rollbackOf string) (*Release, error) {
	var rel *Release
	err := s.withLock(true, func(st *state) error {
		to := st.Versions[pkg][ver]
		if to == nil {
			return fmt.Errorf("%w: 版本 %s/%s 不存在", errNotFound, pkg, ver)
		}
		for _, n := range nodes {
			if !nodeIDRe.MatchString(n) {
				return fmt.Errorf("%w: 非法节点 ID %q", errBadInput, n)
			}
		}
		// 全量发布的目标节点 = 当前已知节点；若尚无节点上报，则等节点首次确认时动态纳入。
		targets := append([]string(nil), nodes...)
		gray := true
		if len(targets) == 0 {
			gray = false
			seen := map[string]bool{}
			for _, ns := range st.Nodes {
				if ns.Package == pkg && !seen[ns.Node] {
					seen[ns.Node] = true
					targets = append(targets, ns.Node)
				}
			}
			sort.Strings(targets)
		}
		var from *Version
		if cur := activeRelease(st, pkg); cur != nil {
			from = st.Versions[pkg][cur.ToVersion]
		}
		if from == nil {
			// 首次发布：与最近上传的其他版本对比，让变更摘要仍有意义。
			for _, v := range st.Versions[pkg] {
				if v.Version == ver {
					continue
				}
				if from == nil || v.CreatedAt.After(from.CreatedAt) {
					from = v
				}
			}
		}
		st.Seq++
		acks := make([]NodeAck, len(targets))
		for i, n := range targets {
			acks[i] = NodeAck{Node: n, Digest: to.Digest}
		}
		rel = &Release{
			ID:            fmt.Sprintf("rel-%d", st.Seq),
			Package:       pkg,
			ToVersion:     ver,
			Digest:        to.Digest,
			Gray:          gray,
			TargetNodes:   targets,
			Acks:          acks,
			Status:        StatusPublishing,
			RollbackOf:    rollbackOf,
			ChangeSummary: diffVersions(from, to),
			CreatedAt:     time.Now().UTC(),
		}
		if from != nil {
			rel.FromVersion = from.Version
		}
		st.Releases[rel.ID] = rel
		return nil
	})
	return rel, err
}
