package cmd

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestVersionCmd_Default(t *testing.T) {
	// Default value before SetVersion is called should be non-empty.
	out, err := execRoot(t, "version")
	require.NoError(t, err)
	assert.NotEmpty(t, out)
}

func TestVersionCmd_Set(t *testing.T) {
	SetVersion("v1.2.3")
	t.Cleanup(func() { SetVersion("dev") })

	out, err := execRoot(t, "version")
	require.NoError(t, err)
	assert.Contains(t, out, "v1.2.3")
}
