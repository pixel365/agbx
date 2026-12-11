package config

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	globalEnvironmentConfig = "providers:\n  claude:\n    env: [GLOBAL_KEY]\n"
	localEnvironmentKey     = "LOCAL_KEY"
)

func TestLoadWithGlobalOptional(t *testing.T) {
	for _, contents := range []string{"", "# User defaults\n", "mounts: []\n"} {
		t.Run(contents, func(t *testing.T) {
			globalPath, localPath := configLayerPaths(t)
			if contents != "" {
				writeConfigLayer(t, globalPath, contents)
			}
			writeConfigLayer(t, localPath, validConfigYAML)

			configuration, err := LoadWithGlobal(localPath)

			require.NoError(t, err)
			expected := validConfig
			if contents == "mounts: []\n" {
				expected.Mounts = []Mount{}
			}
			assert.Equal(t, expected, configuration)
		})
	}
}

func TestLoadWithGlobalMergesMountsAndProviders(t *testing.T) {
	globalPath, localPath := configLayerPaths(t)
	globalDirectory, localDirectory := filepath.Dir(globalPath), filepath.Dir(localPath)
	writeConfigLayer(t, filepath.Join(globalDirectory, "shared"), "shared")
	writeConfigLayer(t, filepath.Join(globalDirectory, "claude"), "claude")
	writeConfigLayer(t, filepath.Join(localDirectory, "project"), "project")
	writeConfigLayer(t, filepath.Join(localDirectory, "override"), "override")
	writeConfigLayer(t, globalPath, `mounts:
  - source: shared
    target: /gondon/shared
providers:
  claude:
    mounts:
      - source: claude
        target: /gondon/CLAUDE.md
        read_only: true
    env: [GLOBAL_KEY]
  codex:
    env: [CODEX_KEY]
`)
	writeConfigLayer(t, localPath, validConfigYAML+`mounts:
  - source: project
    target: /gondon/project
providers:
  claude:
    mounts:
      - source: override
        target: /gondon/./CLAUDE.md
        read_only: false
    env: [LOCAL_KEY]
`)

	configuration, err := LoadWithGlobal(localPath)

	require.NoError(t, err)
	require.Len(t, configuration.Mounts, 2)
	assert.Equal(t, filepath.Join(globalDirectory, "shared"), configuration.Mounts[0].Source)
	assert.Equal(t, filepath.Join(localDirectory, "project"), configuration.Mounts[1].Source)
	provider := configuration.Providers[testProviderName]
	require.Len(t, provider.Mounts, 1)
	assert.Equal(t, filepath.Join(localDirectory, "override"), provider.Mounts[0].Source)
	assert.False(t, provider.Mounts[0].IsReadOnly())
	assert.Equal(t, []string{localEnvironmentKey}, provider.Env)
	assert.Equal(t, []string{"CODEX_KEY"}, configuration.Providers[otherProviderName].Env)
}

func TestLoadWithGlobalReportTracksOverrides(t *testing.T) {
	testCases := []struct {
		name   string
		global string
		local  string
		paths  []string
	}{
		{name: "identical values", global: validConfigYAML, local: validConfigYAML},
		{
			name:   "new settings",
			global: "{}",
			local:  validConfigYAML + "providers:\n  claude:\n    env: [NEW_KEY]\n",
		},
		{
			name:   "replace image",
			global: validConfigYAML + "  digest: sha256:abc\n",
			local:  validConfigYAML,
			paths:  []string{"image"},
		},
		{
			name:   "replace environment list",
			global: globalEnvironmentConfig,
			local:  validConfigYAML + "providers:\n  claude:\n    env: [LOCAL_KEY]\n",
			paths:  []string{"providers.claude.env"},
		},
		{
			name:   "clear list",
			global: "mounts: [{source: missing, target: /gondon/docs}]\n",
			local:  validConfigYAML + "mounts: []\n",
			paths:  []string{"mounts"},
		},
		{
			name:   "clear section",
			global: globalEnvironmentConfig,
			local:  validConfigYAML + "providers: null\n",
			paths:  []string{"providers"},
		},
		{
			name: "explicit zero",
			global: "network:\n  audit:\n    log_directory: logs\n" +
				"    retention:\n      max_runs: 10\n",
			local: validConfigYAML + "network:\n  audit:\n    retention:\n      max_runs: 0\n",
			paths: []string{"network.audit.retention.max_runs"},
		},
		{
			name:   "replace mount by normalized target",
			global: "mounts: [{source: missing, target: /gondon/docs, read_only: true}]\n",
			local:  validConfigYAML + "mounts: [{source: source, target: /gondon/./docs, read_only: false}]\n",
			paths:  []string{`mounts[target="/gondon/docs"]`},
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			globalPath, localPath := configLayerPaths(t)
			writeConfigLayer(t, filepath.Join(filepath.Dir(localPath), "source"), "instructions")
			writeConfigLayer(t, globalPath, testCase.global)
			writeConfigLayer(t, localPath, testCase.local)

			_, overrides, err := LoadWithGlobalReport(localPath)

			require.NoError(t, err)
			var paths []string
			for _, override := range overrides {
				paths = append(paths, override.Path)
				assert.NotNil(t, override.Global)
				assert.NotNil(t, override.Local)
			}
			assert.Equal(t, testCase.paths, paths)
		})
	}
}

func TestLoadWithGlobalReportPreservesPreviousValues(t *testing.T) {
	globalPath, localPath := configLayerPaths(t)
	writeConfigLayer(t, globalPath, globalEnvironmentConfig)
	writeConfigLayer(t, localPath, validConfigYAML+"providers:\n  claude:\n    env: [LOCAL_KEY]\n")

	_, overrides, err := LoadWithGlobalReport(localPath)

	require.NoError(t, err)
	require.Len(t, overrides, 1)
	var globalNames, localNames []string
	require.NoError(t, overrides[0].Global.Decode(&globalNames))
	require.NoError(t, overrides[0].Local.Decode(&localNames))
	assert.Equal(t, []string{"GLOBAL_KEY"}, globalNames)
	assert.Equal(t, []string{localEnvironmentKey}, localNames)
}

func TestLoadWithGlobalReportComparesResolvedPaths(t *testing.T) {
	for _, localSource := range []string{"source", "${GONDON_TEST_MOUNT_SOURCE}"} {
		t.Run(localSource, func(t *testing.T) {
			globalPath, localPath := configLayerPaths(t)
			globalSource := filepath.Join(filepath.Dir(globalPath), "source")
			writeConfigLayer(t, globalSource, "global instructions")
			writeConfigLayer(t, filepath.Join(filepath.Dir(localPath), "source"), "local instructions")
			t.Setenv(mountSourceEnvironment, globalSource)
			writeConfigLayer(t, globalPath, "mounts: [{source: source, target: /gondon/docs}]\n")
			writeConfigLayer(t, localPath, validConfigYAML+"mounts: [{source: \""+localSource+
				"\", target: /gondon/docs}]\n")

			_, overrides, err := LoadWithGlobalReport(localPath)

			require.NoError(t, err)
			if localSource == "source" {
				require.Len(t, overrides, 1)
			} else {
				assert.Empty(t, overrides)
			}
		})
	}
}

func TestLoadWithGlobalOverridesExplicitValues(t *testing.T) {
	globalPath, localPath := configLayerPaths(t)
	writeConfigLayer(t, globalPath, validConfigYAML+`network:
  audit:
    log_directory: logs
    retention:
      max_runs: 10
      max_age: 24h
providers:
  claude:
    mounts:
      - source: nonexistent
        target: /gondon/CLAUDE.md
    env: [GLOBAL_KEY]
`)
	writeConfigLayer(t, localPath, `network:
  audit:
    retention:
      max_runs: 0
      max_age: ""
providers:
  claude:
    mounts: []
    env: []
`)

	configuration, err := LoadWithGlobal(localPath)

	require.NoError(t, err)
	assert.Equal(t, validConfig.Image, configuration.Image)
	assert.Equal(t, currentVersion, configuration.Version)
	assert.Equal(t, AuditRetention{}, configuration.Network.Audit.Retention)
	assert.Equal(t, filepath.Join(filepath.Dir(globalPath), "logs"), configuration.Network.Audit.LogDirectory)
	assert.Empty(t, configuration.Providers[testProviderName].Mounts)
	assert.Empty(t, configuration.Providers[testProviderName].Env)
}

func TestLoadWithGlobalResolvesInheritedAndOverriddenPaths(t *testing.T) {
	globalPath, localPath := configLayerPaths(t)
	for _, directory := range []string{filepath.Dir(globalPath), filepath.Dir(localPath)} {
		writeConfigLayer(t, filepath.Join(directory, additionalDockerfile), "RUN true\n")
	}
	t.Setenv(mountSourceEnvironment, filepath.Dir(globalPath))
	writeConfigLayer(t, filepath.Join(filepath.Dir(globalPath), "shared"), "shared")
	writeConfigLayer(t, globalPath, `prepare:
  dockerfiles: [gondon.Dockerfile]
mounts:
  - source: ${GONDON_TEST_MOUNT_SOURCE}/shared
    target: /gondon/shared
providers:
  claude:
    dockerfiles: [missing.Dockerfile]
network:
  audit:
    log_directory: global-logs
`)
	writeConfigLayer(t, localPath, validConfigYAML+`providers:
  claude:
    dockerfiles: [gondon.Dockerfile]
network:
  audit:
    log_directory: local-logs
`)

	configuration, err := LoadWithGlobal(localPath)

	require.NoError(t, err)
	assert.Equal(t, []string{filepath.Join(filepath.Dir(globalPath), additionalDockerfile)},
		configuration.Prepare.Dockerfiles)
	assert.Equal(t, []string{filepath.Join(filepath.Dir(localPath), additionalDockerfile)},
		configuration.Providers[testProviderName].Dockerfiles)
	assert.Equal(t, filepath.Join(filepath.Dir(globalPath), "shared"), configuration.Mounts[0].Source)
	assert.Equal(t, filepath.Join(filepath.Dir(localPath), "local-logs"), configuration.Network.Audit.LogDirectory)
}

func TestLoadWithGlobalReplacesImageWithoutInheritedDigest(t *testing.T) {
	globalPath, localPath := configLayerPaths(t)
	writeConfigLayer(t, globalPath, validConfigYAML+"  digest: sha256:abc\n")
	writeConfigLayer(t, localPath, validConfigYAML)

	configuration, err := LoadWithGlobal(localPath)

	require.NoError(t, err)
	assert.Equal(t, validConfig.Image, configuration.Image)
}

func TestLoadWithGlobalPreservesScalarText(t *testing.T) {
	for _, contents := range []string{
		"version: 1\nimage:\n  name: example/image\n  tag: 1.20\n",
		"version: 1\ndefaults: &image\n  name: example/image\n  tag: 1.20\nimage: *image\n",
	} {
		t.Run(contents, func(t *testing.T) {
			globalPath, localPath := configLayerPaths(t)
			writeConfigLayer(t, globalPath, "{}")
			writeConfigLayer(t, localPath, contents)

			configuration, err := LoadWithGlobal(localPath)

			require.NoError(t, err)
			assert.Equal(t, "1.20", configuration.Image.Tag)
		})
	}
}

func TestLoadWithGlobalClearsSections(t *testing.T) {
	globalPath, localPath := configLayerPaths(t)
	writeConfigLayer(t, globalPath, validConfigYAML+`mounts:
  - source: missing
    target: /gondon/docs
network:
  policy:
    default: deny
providers:
  claude:
    env: [GLOBAL_KEY]
`)
	writeConfigLayer(t, localPath, "mounts: null\nnetwork: null\nproviders:\n  claude: null\n")

	configuration, err := LoadWithGlobal(localPath)

	require.NoError(t, err)
	assert.Nil(t, configuration.Mounts)
	assert.Equal(t, NetworkConfig{}, configuration.Network)
	assert.Equal(t, ProviderConfig{}, configuration.Providers[testProviderName])
}

func TestLoadWithGlobalMountOverrideUsesDefaultPermissions(t *testing.T) {
	globalPath, localPath := configLayerPaths(t)
	writeConfigLayer(t, filepath.Join(filepath.Dir(localPath), "local"), "local")
	writeConfigLayer(t, globalPath, `mounts:
  - source: missing
    target: /gondon/docs
    read_only: false
`)
	writeConfigLayer(t, localPath, validConfigYAML+`mounts:
  - source: local
    target: /gondon/docs
`)

	configuration, err := LoadWithGlobal(localPath)

	require.NoError(t, err)
	require.Len(t, configuration.Mounts, 1)
	assert.True(t, configuration.Mounts[0].IsReadOnly())
}

func TestLoadWithGlobalPreservesDollarInExpandedPath(t *testing.T) {
	globalPath, localPath := configLayerPaths(t)
	source := filepath.Join(filepath.Dir(globalPath), "with$dollar")
	writeConfigLayer(t, source, "instructions")
	t.Setenv(mountSourceEnvironment, source)
	writeConfigLayer(t, globalPath, `mounts:
  - source: ${GONDON_TEST_MOUNT_SOURCE}
    target: /gondon/docs
`)
	writeConfigLayer(t, localPath, validConfigYAML)

	configuration, err := LoadWithGlobal(localPath)

	require.NoError(t, err)
	assert.Equal(t, source, configuration.Mounts[0].Source)
}

func TestLoadWithGlobalRejectsDirectory(t *testing.T) {
	globalPath, localPath := configLayerPaths(t)
	require.NoError(t, os.MkdirAll(globalPath, 0o700))
	writeConfigLayer(t, localPath, validConfigYAML)

	_, err := LoadWithGlobal(localPath)

	require.ErrorContains(t, err, "read config file")
	assert.ErrorContains(t, err, globalPath)
}

func TestLoadWithGlobalUsesDefaultUserConfigDirectory(t *testing.T) {
	_, localPath := configLayerPaths(t)
	t.Setenv("XDG_CONFIG_HOME", "")
	directory, err := os.UserConfigDir()
	require.NoError(t, err)
	writeConfigLayer(t, filepath.Join(directory, "gondon", "config.yaml"), validConfigYAML)
	writeConfigLayer(t, localPath, "{}")

	configuration, err := LoadWithGlobal(localPath)

	require.NoError(t, err)
	assert.Equal(t, validConfig, configuration)
}

func TestLoadWithGlobalSupportsYAMLAliases(t *testing.T) {
	globalPath, localPath := configLayerPaths(t)
	writeConfigLayer(t, globalPath, `defaults: &defaults
  env: [GLOBAL_KEY]
extra: &extra
  dockerfiles: []
providers:
  claude:
    <<: *defaults
  codex: *defaults
  opencode:
    <<: [*defaults, *extra]
    env: [OPENCODE_KEY]
`)
	writeConfigLayer(t, localPath, validConfigYAML+"providers:\n  claude:\n    env: [LOCAL_KEY]\n")

	configuration, err := LoadWithGlobal(localPath)

	require.NoError(t, err)
	assert.Equal(t, []string{localEnvironmentKey}, configuration.Providers[testProviderName].Env)
	assert.Equal(t, []string{"GLOBAL_KEY"}, configuration.Providers[otherProviderName].Env)
	assert.Equal(t, []string{"OPENCODE_KEY"}, configuration.Providers["opencode"].Env)
	assert.Empty(t, configuration.Providers["opencode"].Dockerfiles)
}

func TestLoadWithGlobalRejectsInvalidConfiguration(t *testing.T) {
	const missingMountConfig = "mounts: [{source: missing, target: /gondon/docs}]\n"

	testCases := []struct {
		name   string
		global string
		local  string
		want   string
	}{
		{name: "malformed global", global: "mounts: [", local: validConfigYAML, want: "parse config file"},
		{name: "duplicate key", global: "version: 1\nversion: 2\n", local: validConfigYAML, want: "parse config file"},
		{name: "invalid global type", global: "mounts: wrong\n", local: validConfigYAML, want: "decode merged config"},
		{name: "invalid local", global: "{}", local: "version: 2\n", want: "unsupported config version 2"},
		{name: "incomplete image", global: "{}", local: "version: 1\n", want: "config image name is required"},
		{name: "missing source", global: missingMountConfig,
			local: validConfigYAML, want: "no such file or directory"},
		{name: "overlapping mounts", global: missingMountConfig,
			local: validConfigYAML + "mounts: [{source: missing, target: /gondon/docs/nested}]\n", want: "overlaps"},
		{name: "duplicate local mounts", global: missingMountConfig,
			local: validConfigYAML + "mounts: [{source: a, target: /gondon/docs}, " +
				"{source: b, target: /gondon/docs}]\n", want: "overlaps"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			globalPath, localPath := configLayerPaths(t)
			writeConfigLayer(t, globalPath, testCase.global)
			writeConfigLayer(t, localPath, testCase.local)

			configuration, err := LoadWithGlobal(localPath)

			require.ErrorContains(t, err, testCase.want)
			assert.Equal(t, Config{}, configuration)
		})
	}
}

func TestLoadWithGlobalRequiresProjectFile(t *testing.T) {
	globalPath, localPath := configLayerPaths(t)
	writeConfigLayer(t, globalPath, validConfigYAML)

	_, err := LoadWithGlobal(localPath)
	require.ErrorIs(t, err, fs.ErrNotExist)
	_, _, err = LoadDefaultWithGlobal(filepath.Dir(localPath))
	require.ErrorIs(t, err, ErrNotFound)
}

func TestLoadDefaultWithGlobalPreservesProjectPath(t *testing.T) {
	for _, contents := range []string{"{}", "", "# Project overrides\n"} {
		t.Run(contents, func(t *testing.T) {
			globalPath, localPath := configLayerPaths(t)
			writeConfigLayer(t, globalPath, validConfigYAML)
			writeConfigLayer(t, localPath, contents)

			configuration, filePath, err := LoadDefaultWithGlobal(filepath.Dir(localPath))

			require.NoError(t, err)
			assert.Equal(t, validConfig, configuration)
			assert.Equal(t, localPath, filePath)
		})
	}
}

func configLayerPaths(t *testing.T) (string, string) {
	t.Helper()
	userDirectory := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", userDirectory)
	// UserConfigDir uses HOME on macOS and AppData on Windows.
	t.Setenv("HOME", userDirectory)
	t.Setenv("AppData", userDirectory)
	userConfigDirectory, err := os.UserConfigDir()
	require.NoError(t, err)

	return filepath.Join(userConfigDirectory, "gondon", "config.yaml"),
		filepath.Join(t.TempDir(), defaultYAMLFileName)
}

func writeConfigLayer(t *testing.T, filePath string, contents string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(filePath), 0o700))
	require.NoError(t, os.WriteFile(filePath, []byte(contents), 0o600))
}
