package main

import (
	"fmt"
	"time"
)

// registerNode 节点上线/心跳注册，上报当前运行的版本与内容摘要。
func (s *Store) registerNode(node, pkg, ver, digest string) (*NodeState, error) {
	if !nodeIDRe.MatchString(node) {
		return nil, fmt.Errorf("%w: 非法节点 ID %q", errBadInput, node)
	}
	if !pkgNameRe.MatchString(pkg) {
		return nil, fmt.Errorf("%w: 非法规则包名 %q", errBadInput, pkg)
	}
	ns := &NodeState{
		Node:    node,
		Package: pkg,
		Version: ver,
		Digest:  digest,
		Updated: time.Now().UTC(),
	}
	err := s.withLock(true, func(st *state) error {
		st.Nodes[node+"|"+pkg] = ns
		return nil
	})
	return ns, err
}
