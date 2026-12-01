package rotation

import (
	"context"
	"path"
	"strings"
)

const (
	PermissionRead     = "secrets.read"
	PermissionWrite    = "secrets.write"
	PermissionDerive   = "keys.derive"
	PermissionRollback = "secrets.rollback"
)

var requiredPermissions = []struct {
	step       Step
	permission string
}{
	{StepRead, PermissionRead},
	{StepWrite, PermissionWrite},
	{StepDerive, PermissionDerive},
	{StepRollback, PermissionRollback},
}

// Authorizer is deliberately namespace-aware so a production-only grant can
// never be mistaken for a grant on the rehearsal namespace.
type Authorizer interface {
	Can(ctx context.Context, namespace, permission string) bool
}

// PermissionSet is a namespace-aware authorizer. A bare "<permission>" or "*"
// grants globally for local console use. "<namespace>:<permission>" and
// "<namespace>:*" restrict the grant to a namespace; the namespace portion may
// use path.Match patterns such as "rehearsal-*". "*:<permission>" grants one
// permission globally.
type PermissionSet []string

func (p PermissionSet) Can(_ context.Context, namespace, permission string) bool {
	for _, grant := range p {
		if grant == "*" || grant == permission {
			return true
		}
		namespacePattern, grantedPermission, found := strings.Cut(grant, ":")
		if !found || (grantedPermission != "*" && grantedPermission != permission) {
			continue
		}
		matched, err := path.Match(namespacePattern, namespace)
		if err == nil && matched {
			return true
		}
	}
	return false
}
