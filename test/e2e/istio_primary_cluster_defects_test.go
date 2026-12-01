//go:build e2e
// +build e2e

package e2e

import (
	"testing"

	"github.com/argoproj/argo-rollouts/test/fixtures"
)

// A primary-cluster Secret without a data entry has no kubeconfig to take.
// GetPrimaryClusterDynamicClient should give no cluster ID and no client, as
// for no Secret at all, so that the controller uses its own cluster. The
// controller calls it once as it starts (controller/options.go), so a panic
// here ends the controller before it reconciles anything, and again each time
// it is started while the Secret is there.
func TestIstioPrimaryClusterSecretWithoutData(t *testing.T) {
	fixtures.KnownFailure(t, "a primary-cluster Secret without a data entry makes GetPrimaryClusterDynamicClient call a method of a nil config (test/migration-reports/fix-plans/istio-primary-cluster-secret-without-data-panics.md)")
	s := fixtures.New(t)
	defer s.ReportPanic()
	istioPrimarySecret(s, s.Namespace(), "without-data", "true", nil)
	istioPrimaryClusterIs(s, s.Namespace(), "", "")
}
