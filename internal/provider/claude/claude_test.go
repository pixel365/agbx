package claude

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pixel365/gondon/internal/config"
	"github.com/pixel365/gondon/internal/provider"
)

const helpArgument = "--help"

func TestProviderBuildRecipe(t *testing.T) {
	image := config.Image{
		Name:   "example/image",
		Tag:    "1.0",
		Digest: "sha256:abc",
	}

	recipe, err := New().BuildRecipe(image)

	require.NoError(t, err)
	assert.Equal(t, provider.NewBuildRecipe(image, dockerfile), recipe)
}

func TestProviderCommand(t *testing.T) {
	command, err := New().Command([]string{helpArgument}, nil)

	require.NoError(t, err)
	assert.Equal(t, []string{"gondon-claude", helpArgument}, command)
}

func TestProviderCommandAddsAdditionalMountDirectory(t *testing.T) {
	command, err := New().Command(
		[]string{helpArgument},
		[]config.Mount{{Source: "instructions", Target: config.AdditionalMountDirectory}},
	)

	require.NoError(t, err)
	assert.Equal(
		t,
		[]string{"gondon-claude", "--add-dir", config.AdditionalMountDirectory, helpArgument},
		command,
	)
}

func TestProviderHelp(t *testing.T) {
	help := New().Help()

	assert.Equal(t, "Run Claude Code in the configured container", help.Short)
	assert.Contains(t, help.Example, "gondon claude -p")
}
