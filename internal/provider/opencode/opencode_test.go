package opencode

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pixel365/gondon/internal/config"
	"github.com/pixel365/gondon/internal/provider"
)

const (
	binaryName = "gondon-opencode"
	runCommand = "run"
	testPrompt = "Describe this project"
)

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
	tests := []struct {
		name     string
		args     []string
		expected []string
	}{
		{name: "interactive", expected: []string{binaryName}},
		{name: "help", args: []string{"--help"}, expected: []string{binaryName, "--help"}},
		{name: "version", args: []string{"--version"}, expected: []string{binaryName, "--version"}},
		{
			name:     "prompt",
			args:     []string{runCommand, "--format", "json", testPrompt},
			expected: []string{binaryName, runCommand, "--format", "json", testPrompt},
		},
		{
			name:     "authentication",
			args:     []string{"auth", "login"},
			expected: []string{binaryName, "auth", "login"},
		},
		{
			name:     "explicit server",
			args:     []string{"--server", "http://localhost:4096"},
			expected: []string{binaryName, "--server", "http://localhost:4096"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			command, err := New().Command(test.args, nil)

			require.NoError(t, err)
			assert.Equal(t, test.expected, command)
		})
	}
}

func TestProviderCommandWithMounts(t *testing.T) {
	command, err := New().Command(
		[]string{runCommand, testPrompt},
		[]config.Mount{{Source: "opencode.json", Target: "/gondon/opencode/opencode.json"}},
	)

	require.NoError(t, err)
	assert.Equal(t, []string{binaryName, runCommand, testPrompt}, command)
}

func TestProviderHelp(t *testing.T) {
	help := New().Help()

	assert.Equal(t, "Run OpenCode in the configured container", help.Short)
	assert.Contains(t, help.Long, "/gondon/opencode/opencode.json")
	assert.Contains(t, help.Example, "gondon opencode run")
}
