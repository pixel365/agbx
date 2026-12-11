package cmd

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pixel365/gondon/internal/docker"
	"github.com/pixel365/gondon/internal/provider/claude"
	"github.com/pixel365/gondon/internal/provider/codex"
	"github.com/pixel365/gondon/internal/provider/opencode"
)

const (
	checkCommand   = "check"
	configFlag     = "--config"
	helpCommand    = "help"
	validConfig    = "version: 1\nimage:\n  name: example/image\n  tag: latest\n"
	versionCommand = "version"
)

func TestRootCommandAllowsMissingDefaultConfigFile(t *testing.T) {
	changeWorkingDirectory(t, t.TempDir())

	var out bytes.Buffer
	cmd := newRootCommand(availableDockerClientFactory)
	cmd.SetArgs([]string{versionCommand})
	cmd.SetOut(&out)

	require.NoError(t, cmd.Execute())
	assert.Equal(t, "dev\n", out.String())
}

func TestNewProviderRegistryRegistersProviders(t *testing.T) {
	providers := mustProviderRegistry()
	registeredClaude, err := providers.Lookup(claude.New().Name())

	require.NoError(t, err)
	assert.Equal(t, claude.New(), registeredClaude)

	registeredCodex, err := providers.Lookup(codex.New().Name())

	require.NoError(t, err)
	assert.Equal(t, codex.New(), registeredCodex)

	registeredOpenCode, err := providers.Lookup(opencode.New().Name())

	require.NoError(t, err)
	assert.Equal(t, opencode.New(), registeredOpenCode)
}

func TestRootCommandLoadsExplicitConfigFile(t *testing.T) {
	filePath := filepath.Join(t.TempDir(), "config.yaml")
	require.NoError(t, os.WriteFile(filePath, []byte(validConfig), 0o600))

	var out bytes.Buffer
	cmd := NewRootCommand()
	cmd.SetArgs([]string{configFlag, filePath, versionCommand})
	cmd.SetOut(&out)

	require.NoError(t, cmd.Execute())
	assert.Equal(t, "dev\n", out.String())
}

func TestRootCommandRejectsMissingExplicitConfigFile(t *testing.T) {
	missingFile := filepath.Join(t.TempDir(), "missing.yaml")

	cmd := NewRootCommand()
	cmd.SetArgs([]string{configFlag, missingFile, versionCommand})
	cmd.SetErr(io.Discard)

	require.Error(t, cmd.Execute())
}

func TestRootCommandChecksDefaultConfigFile(t *testing.T) {
	directory := t.TempDir()
	changeWorkingDirectory(t, directory)
	require.NoError(
		t,
		os.WriteFile(filepath.Join(directory, ".gondon.yaml"), []byte(validConfig), 0o600),
	)

	var out bytes.Buffer
	cmd := newRootCommand(availableDockerClientFactory)
	cmd.SetArgs([]string{checkCommand})
	cmd.SetOut(&out)

	require.NoError(t, cmd.Execute())
	assert.Equal(t, "Configuration is valid.\nDocker daemon is available.\n", out.String())
}

func TestRootCommandChecksExplicitConfigFile(t *testing.T) {
	filePath := filepath.Join(t.TempDir(), "config.yaml")
	require.NoError(t, os.WriteFile(filePath, []byte(validConfig), 0o600))

	var out bytes.Buffer
	cmd := newRootCommand(availableDockerClientFactory)
	cmd.SetArgs([]string{configFlag, filePath, checkCommand})
	cmd.SetOut(&out)

	require.NoError(t, cmd.Execute())
	assert.Equal(t, "Configuration is valid.\nDocker daemon is available.\n", out.String())
}

func TestRootCommandRunsProviderAtTopLevel(t *testing.T) {
	directory := t.TempDir()
	changeWorkingDirectory(t, directory)
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	require.NoError(
		t,
		os.WriteFile(filepath.Join(directory, ".gondon.yaml"), []byte(validConfig), 0o600),
	)

	cmd := newRootCommand(availableDockerClientFactory)
	cmd.SetArgs([]string{claude.New().Name()})

	require.NoError(t, cmd.Execute())
}

func TestRootCommandShowsProviderHelp(t *testing.T) {
	var out bytes.Buffer
	cmd := newRootCommand(availableDockerClientFactory)
	cmd.SetArgs([]string{helpCommand, claude.New().Name()})
	cmd.SetOut(&out)

	require.NoError(t, cmd.Execute())
	assert.Contains(t, out.String(), "Run Claude Code in the prepared project environment")
	assert.Contains(t, out.String(), "gondon claude -p")
}

func TestRootCommandShowsGroupedHelp(t *testing.T) {
	var out bytes.Buffer
	cmd := newRootCommand(availableDockerClientFactory)
	cmd.SetArgs([]string{helpCommand})
	cmd.SetOut(&out)

	require.NoError(t, cmd.Execute())
	assert.Contains(t, out.String(), "Getting started:")
	assert.Contains(t, out.String(), "Provider environments:")
	assert.Contains(t, out.String(), "Network access:")
	assert.Contains(t, out.String(), "Providers:")
	assert.Contains(t, out.String(), "Information:")
	assert.Contains(t, out.String(), "gondon claude")
}

func TestRootCommandsDescribeThemselves(t *testing.T) {
	assertCommandHelp(t, newRootCommand(availableDockerClientFactory))
}

func assertCommandHelp(t *testing.T, command *cobra.Command) {
	t.Helper()
	if command.Name() != helpCommand {
		assert.NotEmpty(t, command.Short, command.CommandPath())
		assert.NotEmpty(t, command.Long, command.CommandPath())
		assert.NotEmpty(t, command.Example, command.CommandPath())
	}
	for _, childCommand := range command.Commands() {
		assertCommandHelp(t, childCommand)
	}
}

func TestRootCommandShowsNetworkLearnHelp(t *testing.T) {
	var out bytes.Buffer
	cmd := newRootCommand(availableDockerClientFactory)
	cmd.SetArgs([]string{helpCommand, "network", "learn"})
	cmd.SetOut(&out)

	require.NoError(t, cmd.Execute())
	assert.Contains(t, out.String(), "Run a provider with temporary network audit logging")
	assert.Contains(t, out.String(), "gondon network learn claude")
}

func TestRootCommandShowsCacheListHelp(t *testing.T) {
	var out bytes.Buffer
	cmd := newRootCommand(availableDockerClientFactory)
	cmd.SetArgs([]string{helpCommand, "cache", "list"})
	cmd.SetOut(&out)

	require.NoError(t, cmd.Execute())
	assert.Contains(t, out.String(), "List prepared images associated with the selected project")
	assert.Contains(t, out.String(), "gondon cache list")
}

func TestRootCommandRejectsMissingDefaultConfigFile(t *testing.T) {
	changeWorkingDirectory(t, t.TempDir())

	cmd := newRootCommand(availableDockerClientFactory)
	cmd.SetArgs([]string{checkCommand})
	cmd.SetErr(io.Discard)

	require.Error(t, cmd.Execute())
}

func TestRootCommandRejectsUnavailableDockerDaemon(t *testing.T) {
	directory := t.TempDir()
	changeWorkingDirectory(t, directory)
	require.NoError(
		t,
		os.WriteFile(filepath.Join(directory, ".gondon.yaml"), []byte(validConfig), 0o600),
	)

	cmd := newRootCommand(unavailableDockerClientFactory)
	cmd.SetArgs([]string{checkCommand})
	cmd.SetErr(io.Discard)

	require.ErrorIs(t, cmd.Execute(), errDockerUnavailable)
}

type availableDockerClient struct{}

func (availableDockerClient) Ping(context.Context) error {
	return nil
}

func (availableDockerClient) Close() error {
	return nil
}

func (availableDockerClient) Run(context.Context, docker.RunRequest) error {
	return nil
}

func (availableDockerClient) Build(context.Context, docker.BuildRequest) error {
	return nil
}

func (availableDockerClient) HasImage(context.Context, string) (bool, error) {
	return true, nil
}

func (availableDockerClient) ListPreparedImages(context.Context) ([]docker.PreparedImage, error) {
	return nil, nil
}

func (availableDockerClient) RemovePreparedImage(context.Context, docker.PreparedImage) error {
	return nil
}

func availableDockerClientFactory() (dockerClient, error) {
	return availableDockerClient{}, nil
}

var errDockerUnavailable = errors.New("docker daemon is unavailable")

type unavailableDockerClient struct{}

func (unavailableDockerClient) Ping(context.Context) error {
	return errDockerUnavailable
}

func (unavailableDockerClient) Close() error {
	return nil
}

func (unavailableDockerClient) Run(context.Context, docker.RunRequest) error {
	return nil
}

func (unavailableDockerClient) Build(context.Context, docker.BuildRequest) error {
	return nil
}

func (unavailableDockerClient) HasImage(context.Context, string) (bool, error) {
	return true, nil
}

func (unavailableDockerClient) ListPreparedImages(context.Context) ([]docker.PreparedImage, error) {
	return nil, nil
}

func (unavailableDockerClient) RemovePreparedImage(context.Context, docker.PreparedImage) error {
	return nil
}

func unavailableDockerClientFactory() (dockerClient, error) {
	return unavailableDockerClient{}, nil
}

func changeWorkingDirectory(t *testing.T, directory string) {
	t.Helper()
	userDirectory := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", userDirectory)
	t.Setenv("HOME", userDirectory)
	t.Setenv("AppData", userDirectory)
	t.Setenv("XDG_STATE_HOME", t.TempDir())

	previousDirectory, err := os.Getwd()
	require.NoError(t, err)
	require.NoError(t, os.Chdir(directory))
	t.Cleanup(func() {
		require.NoError(t, os.Chdir(previousDirectory))
	})
}
