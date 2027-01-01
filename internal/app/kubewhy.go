package app

import (
	"context"

	"github.com/argentumseven/gigaputty/internal/automation"
	"github.com/argentumseven/gigaputty/internal/model"
)

// KubeWhy tells what keeps the pods of a workload from running. Without
// anything there is none.
func (a *App) KubeWhy(k model.KubeOptions) ([]automation.Trouble, error) {
	return askKube(a, k, func(ctx context.Context, x *automation.Kube) ([]automation.Trouble, error) {
		return x.Why(ctx, k.Namespace, k.Workload, k.Selector)
	})
}

// KubeVersions are the last two ways in which a workload made its pods.
func (a *App) KubeVersions(k model.KubeOptions) ([]automation.Version, error) {
	return askKube(a, k, func(ctx context.Context, x *automation.Kube) ([]automation.Version, error) {
		return x.Versions(ctx, k.Namespace, k.Workload, k.Selector)
	})
}

// KubeSecrets reads the values of a secret, which are kept nowhere.
func (a *App) KubeSecrets(k model.KubeOptions) ([]automation.Secret, error) {
	return askKube(a, k, func(ctx context.Context, x *automation.Kube) ([]automation.Secret, error) {
		kind, name, _ := automation.KubeWorkload(k.Workload)
		if kind != "secret" {
			return nil, errKubeName
		}
		return x.Secrets(ctx, k.Namespace, name)
	})
}
