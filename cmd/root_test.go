package cmd

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v4"

	"github.com/pixel365/gondon/internal/config"
	"github.com/pixel365/gondon/internal/docker"
	"github.com/pixel365/gondon/internal/provider/claude"
	"github.com/pixel365/gondon/internal/provider/codex"
	"github.com/pixel365/gondon/internal/provider/opencode"
)

const (
	checkCommand   = "check"
	configCommand  = "config"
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

func TestRootCommandPrintsEffectiveConfig(t *testing.T) {
	for _, fileName := range []string{".gondon.yaml", "selected.yaml"} {
		for _, verboseFlag := range []string{"", "--verbose", "-v"} {
			t.Run(fileName+"/"+verboseFlag, func(t *testing.T) {
				directory := t.TempDir()
				changeWorkingDirectory(t, directory)
				userDirectory, err := os.UserConfigDir()
				require.NoError(t, err)
				globalDirectory := filepath.Join(userDirectory, "gondon")
				require.NoError(t, os.MkdirAll(globalDirectory, 0o700))
				globalSource := filepath.Join(globalDirectory, "opencode.json")
				require.NoError(t, os.WriteFile(globalSource, []byte("{}"), 0o600))
				require.NoError(t, os.WriteFile(filepath.Join(globalDirectory, "config.yaml"), []byte(`mounts:
  - source: opencode.json
    target: /gondon/shared
providers:
  opencode:
    mounts:
      - source: opencode.json
        target: /gondon/opencode/opencode.json
    env: [GLOBAL_KEY]
`), 0o600))
				localSource := filepath.Join(directory, "instructions.md")
				require.NoError(t, os.WriteFile(localSource, nil, 0o600))
				contents := validConfig + `mounts:
  - source: instructions.md
    target: /gondon/shared
    read_only: false
providers:
  opencode:
    env: [CONFIG_TEST_API_KEY]
`
				filePath := filepath.Join(directory, fileName)
				require.NoError(t, os.WriteFile(filePath, []byte(contents), 0o600))
				t.Setenv("CONFIG_TEST_API_KEY", "secret-that-must-not-be-printed")
				var out bytes.Buffer
				cmd := newRootCommand(unavailableDockerClientFactory)
				args := []string{configCommand}
				if fileName != ".gondon.yaml" {
					args = []string{configFlag, filePath, configCommand}
				}
				if verboseFlag != "" {
					args = append(args, verboseFlag)
				}
				cmd.SetArgs(args)
				cmd.SetOut(&out)

				require.NoError(t, cmd.Execute())
				var configuration config.Config
				require.NoError(t, yaml.Unmarshal(out.Bytes(), &configuration))
				assert.Equal(t, 1, configuration.Version)
				assert.Equal(t, "example/image", configuration.Image.Name)
				require.Len(t, configuration.Mounts, 1)
				assert.Equal(t, localSource, configuration.Mounts[0].Source)
				assert.False(t, configuration.Mounts[0].IsReadOnly())
				opencodeConfig := configuration.Providers["opencode"]
				require.Len(t, opencodeConfig.Mounts, 1)
				assert.Equal(t, globalSource, opencodeConfig.Mounts[0].Source)
				assert.Equal(t, []string{"CONFIG_TEST_API_KEY"}, opencodeConfig.Env)
				assert.NotContains(t, out.String(), "secret-that-must-not-be-printed")
				if verboseFlag != "" {
					assert.Contains(t, out.String(), "# Local overrides of global configuration:")
					assert.Contains(t, out.String(), `# mounts[target="/gondon/shared"]:`)
					assert.Contains(t, out.String(), "# providers.opencode.env:")
					assertEnvironmentOverrideComment(t, out.String())
				} else {
					assert.NotContains(t, out.String(), "# Local overrides")
					assert.NotContains(t, out.String(), "GLOBAL_KEY")
				}
			})
		}
	}
}

func TestRootCommandPrintsConfigWithoutUserDefaults(t *testing.T) {
	directory := t.TempDir()
	changeWorkingDirectory(t, directory)
	require.NoError(t, os.WriteFile(filepath.Join(directory, ".gondon.yaml"), []byte(validConfig), 0o600))
	var out bytes.Buffer
	cmd := newRootCommand(unavailableDockerClientFactory)
	cmd.SetArgs([]string{configCommand})
	cmd.SetOut(&out)

	require.NoError(t, cmd.Execute())
	assert.YAMLEq(t, validConfig, out.String())
}

func assertEnvironmentOverrideComment(t *testing.T, output string) {
	t.Helper()
	_, report, found := strings.Cut(output, "# providers.opencode.env:\n")
	require.True(t, found)
	var values strings.Builder
	for line := range strings.SplitSeq(report, "\n") {
		value, comment := strings.CutPrefix(line, "#   ")
		if !comment {
			break
		}
		values.WriteString(value)
		values.WriteByte('\n')
	}
	assert.YAMLEq(t, "global: [GLOBAL_KEY]\nlocal: [CONFIG_TEST_API_KEY]\n", values.String())
}

func TestRootCommandConfigVerboseWithoutOverrides(t *testing.T) {
	for _, globalExists := range []bool{false, true} {
		t.Run(fmt.Sprint(globalExists), func(t *testing.T) {
			directory := t.TempDir()
			changeWorkingDirectory(t, directory)
			if globalExists {
				userDirectory, err := os.UserConfigDir()
				require.NoError(t, err)
				globalDirectory := filepath.Join(userDirectory, "gondon")
				require.NoError(t, os.MkdirAll(globalDirectory, 0o700))
				require.NoError(t, os.WriteFile(filepath.Join(globalDirectory, "config.yaml"),
					[]byte(validConfig), 0o600))
			}
			require.NoError(t, os.WriteFile(filepath.Join(directory, ".gondon.yaml"), []byte(validConfig), 0o600))
			var out bytes.Buffer
			cmd := newRootCommand(unavailableDockerClientFactory)
			cmd.SetArgs([]string{configCommand, "--verbose"})
			cmd.SetOut(&out)

			require.NoError(t, cmd.Execute())
			assert.Contains(t, out.String(), "# No global settings were overridden.")
			assert.YAMLEq(t, validConfig, out.String())
		})
	}
}

func TestRootCommandDoesNotPrintInvalidConfig(t *testing.T) {
	testCases := []struct {
		name     string
		contents string
		want     string
	}{
		{name: "missing project", want: "config file not found"},
		{name: "invalid YAML", contents: "image: [", want: "parse config file"},
		{name: "invalid version", contents: "version: 2\n", want: "unsupported config version 2"},
		{
			name: "missing source",
			contents: validConfig + "mounts:\n  - source: missing\n" +
				"    target: /gondon/missing\n",
			want: "resolve config mounts",
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			directory := t.TempDir()
			changeWorkingDirectory(t, directory)
			if testCase.contents != "" {
				require.NoError(t, os.WriteFile(filepath.Join(directory, ".gondon.yaml"),
					[]byte(testCase.contents), 0o600))
			}
			var out bytes.Buffer
			cmd := newRootCommand(unavailableDockerClientFactory)
			cmd.SetArgs([]string{configCommand})
			cmd.SetOut(&out)
			cmd.SetErr(io.Discard)
			cmd.SilenceUsage = true

			err := cmd.Execute()

			require.ErrorContains(t, err, testCase.want)
			assert.Empty(t, out.String())
		})
	}
}

func TestRootCommandConfigRejectsArguments(t *testing.T) {
	var out bytes.Buffer
	cmd := newRootCommand(unavailableDockerClientFactory)
	cmd.SetArgs([]string{configCommand, "unexpected"})
	cmd.SetOut(&out)
	cmd.SetErr(io.Discard)
	cmd.SilenceUsage = true

	require.Error(t, cmd.Execute())
	assert.Empty(t, out.String())
}

func TestRootCommandConfigReturnsWriterError(t *testing.T) {
	directory := t.TempDir()
	changeWorkingDirectory(t, directory)
	require.NoError(t, os.WriteFile(filepath.Join(directory, ".gondon.yaml"), []byte(validConfig), 0o600))
	cmd := newRootCommand(unavailableDockerClientFactory)
	cmd.SetArgs([]string{configCommand})
	cmd.SetOut(configErrorWriter{})
	cmd.SetErr(io.Discard)
	cmd.SilenceUsage = true

	require.ErrorIs(t, cmd.Execute(), io.ErrClosedPipe)
}

type configErrorWriter struct{}

func (configErrorWriter) Write([]byte) (int, error) {
	return 0, io.ErrClosedPipe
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
