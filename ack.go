package main

import (
	"fmt"
	"time"
)

// ackRelease 节点确认：上报自己实际运行的内容摘要。
// 只有全部目标节点确认且摘要一致，发布才置为 success。
func (s *Store) ackRelease(id, node, digest string) (*Release, error) {
	if !nodeIDRe.MatchString(node) {
		return nil, fmt.Errorf("%w: 非法节点 ID %q", errBadInput, node)
	}
	var rel *Release
	err := s.withLock(true, func(st *state) error {
		r := st.Releases[id]
		if r == nil {
			return fmt.Errorf("%w: 发布 %s 不存在", errNotFound, id)
		}
		if r.Status == StatusRolledBack {
			return fmt.Errorf("%w: 发布 %s 已回滚，不能确认", errConflict, id)
		}
		if digest != r.Digest {
			return fmt.Errorf("%w: 节点摘要 %s 与发布摘要 %s 不一致",
				errConflict, digest, r.Digest)
		}
		// 全量发布时尚未注册的节点，首次确认动态纳入目标集合。
		idx := -1
		for i := range r.Acks {
			if r.Acks[i].Node == node {
				idx = i
				break
			}
		}
		if idx < 0 {
			if r.Gray {
				return fmt.Errorf("%w: 节点 %s 不在灰度目标列表中", errConflict, node)
			}
			r.Acks = append(r.Acks, NodeAck{Node: node, Digest: r.Digest})
			r.TargetNodes = append(r.TargetNodes, node)
			idx = len(r.Acks) - 1
		}
		r.Acks[idx].Acked = true
		r.Acks[idx].AckedAt = time.Now().UTC()

		key := node + "|" + r.Package
		st.Nodes[key] = &NodeState{
			Node:    node,
			Package: r.Package,
			Version: r.ToVersion,
			Digest:  r.Digest,
			Updated: time.Now().UTC(),
		}

		if allAcked(r) {
			r.Status = StatusSuccess
			r.FinishedAt = time.Now().UTC()
		}
		rel = r
		return nil
	})
	return rel, err
}

func allAcked(r *Release) bool {
	if len(r.Acks) == 0 {
		return false // 尚无目标节点，不能算全量成功
	}
	for _, a := range r.Acks {
		if !a.Acked {
			return false
		}
	}
	return true
}

// rollbackRelease 快速回滚：以回滚前的版本创建一次新发布，目标节点沿用原发布。
func (s *Store) rollbackRelease(id string) (*Release, error) {
	var rollback *Release
	err := s.withLock(true, func(st *state) error {
		r := st.Releases[id]
		if r == nil {
			return fmt.Errorf("%w: 发布 %s 不存在", errNotFound, id)
		}
		if r.Status == StatusRolledBack {
			return fmt.Errorf("%w: 发布 %s 已回滚", errConflict, id)
		}
		if r.FromVersion == "" {
			return fmt.Errorf("%w: 发布 %s 是首个版本，无可回滚版本", errConflict, id)
		}
		r.Status = StatusRolledBack
		r.FinishedAt = time.Now().UTC()
		return nil
	})
	if err != nil {
		return nil, err
	}
	// 读取原发布信息以创建回滚发布。
	var pkg, fromVer string
	var nodes []string
	var gray bool
	if err := s.withLock(false, func(st *state) error {
		r := st.Releases[id]
		pkg, fromVer, gray = r.Package, r.FromVersion, r.Gray
		if gray {
			nodes = append(nodes, r.TargetNodes...)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	rollback, err = s.createRelease(pkg, fromVer, nodes, id)
	if err != nil {
		return nil, err
	}
	return rollback, nil
}
