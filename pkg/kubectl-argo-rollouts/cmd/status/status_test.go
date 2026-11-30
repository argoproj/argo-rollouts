package status

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/argoproj/argo-rollouts/pkg/kubectl-argo-rollouts/options/optionstest"
)

func TestStatusUsage(t *testing.T) {
	o := optionstest.New()
	cmd := NewCmdStatus(o)
	cmd.PersistentPreRunE = o.PersistentPreRunE
	cmd.SetArgs([]string{})
	err := cmd.Execute()

	assert.Error(t, err)
}
