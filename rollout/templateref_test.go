package rollout

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestRemashalMapFails(t *testing.T) {
	err := remarshalMap(nil, struct{}{})
	assert.Error(t, err)
}
