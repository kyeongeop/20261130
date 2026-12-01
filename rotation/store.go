package rotation

import (
	"context"
	"errors"
)

var (
	ErrNotFound           = errors.New("secret or namespace not found")
	ErrProductionMutation = errors.New("rehearsal refused to mutate the production namespace")
)

// SecretRef always points at a namespaced secret. Rehearsal code constructs
// refs only from the generated temporary namespace.
type SecretRef struct {
	Namespace string
	Name      string
}

func (r SecretRef) String() string {
	return "namespace/" + r.Namespace + "/secret/" + r.Name
}

// SecretVersion is an immutable copy of one secret version.
type SecretVersion struct {
	Version int
	Data    []byte
}

// SecretStore is the storage boundary used by the rehearsal engine. The
// implementation must create a synthetic rehearsal-only baseline version 1 in
// CopyServiceConfig; it must not copy production secret material.
type SecretStore interface {
	CopyServiceConfig(ctx context.Context, config ServiceConfig, destination string) error
	ReadSecret(ctx context.Context, ref SecretRef) (SecretVersion, error)
	WriteSecret(ctx context.Context, ref SecretRef, data []byte) (SecretVersion, error)
	DeriveKey(ctx context.Context, ref SecretRef, derivationContext []byte) (SecretVersion, error)
	RollbackSecret(ctx context.Context, ref SecretRef, version int) (SecretVersion, error)
	DeleteNamespace(ctx context.Context, namespace string) error
}

type guardedStore struct {
	inner               SecretStore
	productionNamespace string
}

func guardStore(inner SecretStore, productionNamespace string) *guardedStore {
	return &guardedStore{inner: inner, productionNamespace: productionNamespace}
}

func (g *guardedStore) rehearsalNamespace(namespace string) error {
	if namespace == "" || namespace == g.productionNamespace {
		return ErrProductionMutation
	}
	return nil
}

func (g *guardedStore) CopyServiceConfig(ctx context.Context, config ServiceConfig, destination string) error {
	if err := g.rehearsalNamespace(destination); err != nil {
		return err
	}
	return g.inner.CopyServiceConfig(ctx, config, destination)
}

func (g *guardedStore) ReadSecret(ctx context.Context, ref SecretRef) (SecretVersion, error) {
	if err := g.rehearsalNamespace(ref.Namespace); err != nil {
		return SecretVersion{}, err
	}
	return g.inner.ReadSecret(ctx, ref)
}

func (g *guardedStore) WriteSecret(ctx context.Context, ref SecretRef, data []byte) (SecretVersion, error) {
	if err := g.rehearsalNamespace(ref.Namespace); err != nil {
		return SecretVersion{}, err
	}
	return g.inner.WriteSecret(ctx, ref, data)
}

func (g *guardedStore) DeriveKey(ctx context.Context, ref SecretRef, derivationContext []byte) (SecretVersion, error) {
	if err := g.rehearsalNamespace(ref.Namespace); err != nil {
		return SecretVersion{}, err
	}
	return g.inner.DeriveKey(ctx, ref, derivationContext)
}

func (g *guardedStore) RollbackSecret(ctx context.Context, ref SecretRef, version int) (SecretVersion, error) {
	if err := g.rehearsalNamespace(ref.Namespace); err != nil {
		return SecretVersion{}, err
	}
	return g.inner.RollbackSecret(ctx, ref, version)
}

func (g *guardedStore) DeleteNamespace(ctx context.Context, namespace string) error {
	if err := g.rehearsalNamespace(namespace); err != nil {
		return err
	}
	return g.inner.DeleteNamespace(ctx, namespace)
}
