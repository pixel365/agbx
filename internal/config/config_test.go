package config

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pixel365/gondon/internal/networkpolicy"
)

const (
	exampleImageName         = "example/image"
	additionalMountSource    = "docs"
	additionalMountTarget    = AdditionalMountDirectory + "/docs"
	additionalDockerfile     = "gondon.Dockerfile"
	mountSourceEnvironment   = "GONDON_TEST_MOUNT_SOURCE"
	apiKeyEnvironment        = "API_KEY"
	providerMountSource      = "instructions"
	providerMountTarget      = AdditionalMountDirectory + "/instructions"
	providerDockerfile       = "gondon-claude.Dockerfile"
	auditLogDirectory        = "network-audit"
	auditRedactedHeader      = "Authorization"
	auditRedactedQueryParam  = "access_token"
	allowedNetworkHost       = "api.example.com"
	providerNetworkHost      = "registry.example.com"
	otherProviderName        = "codex"
	otherProviderMountSource = "codex-instructions"
	otherProviderMountTarget = AdditionalMountDirectory + "/codex-instructions"
	testProviderName         = "claude"
	validConfigYAML          = "version: 1\nimage:\n  name: " + exampleImageName + "\n  tag: latest\n"
	validConfigWithMountYAML = "version: 1\nimage:\n  name: " + exampleImageName +
		"\n  tag: latest\nmounts:\n  - source: " + additionalMountSource +
		"\n    target: " + additionalMountTarget + "\n"
)

var validConfig = Config{
	Version: currentVersion,
	Image: Image{
		Name: exampleImageName,
		Tag:  "latest",
	},
}

func TestLoadReadsFile(t *testing.T) {
	filePath := filepath.Join(t.TempDir(), defaultYAMLFileName)
	require.NoError(t, os.WriteFile(filePath, []byte(validConfigYAML), 0o600))

	configuration, err := Load(filePath)

	require.NoError(t, err)
	assert.Equal(t, validConfig, configuration)
}

func TestLoadReadsMounts(t *testing.T) {
	directory := t.TempDir()
	filePath := filepath.Join(directory, defaultYAMLFileName)
	require.NoError(t, os.Mkdir(filepath.Join(directory, additionalMountSource), 0o700))
	require.NoError(t, os.WriteFile(filePath, []byte(validConfigWithMountYAML), 0o600))

	configuration, err := Load(filePath)

	require.NoError(t, err)
	assert.Equal(t, []Mount{{
		Source: filepath.Join(directory, additionalMountSource),
		Target: additionalMountTarget,
	}}, configuration.Mounts)
	assert.True(t, configuration.Mounts[0].IsReadOnly())
}

func TestLoadReadsProviderMounts(t *testing.T) {
	directory := t.TempDir()
	filePath := filepath.Join(directory, defaultYAMLFileName)
	require.NoError(t, os.Mkdir(filepath.Join(directory, providerMountSource), 0o700))
	contents := validConfigYAML + "providers:\n  " + testProviderName + ":\n    mounts:\n" +
		"      - source: " + providerMountSource + "\n        target: " + providerMountTarget + "\n"
	require.NoError(t, os.WriteFile(filePath, []byte(contents), 0o600))

	configuration, err := Load(filePath)

	require.NoError(t, err)
	assert.Equal(t, []Mount{{
		Source: filepath.Join(directory, providerMountSource),
		Target: providerMountTarget,
	}}, configuration.Providers[testProviderName].Mounts)
}

func TestLoadReadsProviderEnvironmentNames(t *testing.T) {
	filePath := filepath.Join(t.TempDir(), defaultYAMLFileName)
	contents := validConfigYAML + "providers:\n  claude:\n    env:\n      - API_KEY\n      - _OPTION2\n"
	require.NoError(t, os.WriteFile(filePath, []byte(contents), 0o600))

	configuration, err := Load(filePath)

	require.NoError(t, err)
	assert.Equal(t, []string{apiKeyEnvironment, "_OPTION2"}, configuration.Providers[testProviderName].Env)
}

func TestConfigValidateRejectsInvalidProviderEnvironmentNames(t *testing.T) {
	for _, name := range []string{"", " ", " API_KEY", "API_KEY ", "API-KEY", "1KEY", "KEY=value", "${KEY}", "KEY\x00"} {
		t.Run(name, func(t *testing.T) {
			configuration := validConfig
			configuration.Providers = map[string]ProviderConfig{
				testProviderName: {Env: []string{name}},
			}

			err := configuration.Validate()

			assert.EqualError(t, err, "config provider \"claude\" env: environment variable 1 has an invalid name")
		})
	}
}

func TestConfigValidateRejectsDuplicateProviderEnvironmentNames(t *testing.T) {
	configuration := validConfig
	configuration.Providers = map[string]ProviderConfig{
		testProviderName: {Env: []string{apiKeyEnvironment, apiKeyEnvironment}},
	}

	err := configuration.Validate()

	assert.EqualError(t, err, "config provider \"claude\" env: environment variable \"API_KEY\" is duplicated")
}

func TestCreateWritesProviderEnvironmentNamesOnly(t *testing.T) {
	t.Setenv(apiKeyEnvironment, "test-secret-not-for-config")
	directory := t.TempDir()
	configuration := validConfig
	configuration.Providers = map[string]ProviderConfig{
		testProviderName: {Env: []string{apiKeyEnvironment}},
	}

	require.NoError(t, Create(directory, configuration))
	// #nosec G304 -- The configuration file was created by this test in its temporary directory.
	contents, err := os.ReadFile(filepath.Join(directory, defaultYAMLFileName))
	require.NoError(t, err)
	assert.Contains(t, string(contents), apiKeyEnvironment)
	assert.NotContains(t, string(contents), "test-secret-not-for-config")
	loaded, err := Load(filepath.Join(directory, defaultYAMLFileName))
	require.NoError(t, err)
	assert.Equal(t, configuration, loaded)
}

func TestLoadReadsDockerfiles(t *testing.T) {
	directory := t.TempDir()
	filePath := filepath.Join(directory, defaultYAMLFileName)
	additionalDockerfilePath := filepath.Join(directory, additionalDockerfile)
	providerDockerfilePath := filepath.Join(directory, providerDockerfile)
	require.NoError(t, os.WriteFile(additionalDockerfilePath, []byte("RUN install tools"), 0o600))
	require.NoError(t, os.WriteFile(providerDockerfilePath, []byte("RUN install plugin"), 0o600))
	contents := validConfigYAML + "prepare:\n  dockerfiles:\n    - " + additionalDockerfile + "\nproviders:\n  " +
		testProviderName + ":\n    dockerfiles:\n      - " + providerDockerfile + "\n"
	require.NoError(t, os.WriteFile(filePath, []byte(contents), 0o600))

	configuration, err := Load(filePath)

	require.NoError(t, err)
	assert.Equal(t, []string{additionalDockerfilePath}, configuration.Prepare.Dockerfiles)
	assert.Equal(
		t,
		[]string{providerDockerfilePath},
		configuration.Providers[testProviderName].Dockerfiles,
	)
}

func TestLoadReadsNetworkAudit(t *testing.T) {
	directory := t.TempDir()
	filePath := filepath.Join(directory, defaultYAMLFileName)
	contents := validConfigYAML + "network:\n  audit:\n    log_directory: " + auditLogDirectory +
		"\n    retention:\n      max_runs: 20\n      max_age: 168h\n    redact:\n      headers:\n        - " +
		auditRedactedHeader + "\n      query_parameters:\n        - " + auditRedactedQueryParam + "\n"
	require.NoError(t, os.WriteFile(filePath, []byte(contents), 0o600))

	configuration, err := Load(filePath)

	require.NoError(t, err)
	require.NotNil(t, configuration.Network.Audit)
	assert.Equal(
		t,
		filepath.Join(directory, auditLogDirectory),
		configuration.Network.Audit.LogDirectory,
	)
	assert.Equal(
		t,
		AuditRetention{MaxRuns: 20, MaxAge: "168h"},
		configuration.Network.Audit.Retention,
	)
	assert.Equal(t, []string{auditRedactedHeader}, configuration.Network.Audit.Redact.Headers)
	assert.Equal(
		t,
		[]string{auditRedactedQueryParam},
		configuration.Network.Audit.Redact.QueryParameters,
	)
}

func TestLoadReadsNetworkPolicy(t *testing.T) {
	directory := t.TempDir()
	filePath := filepath.Join(directory, defaultYAMLFileName)
	contents := validConfigYAML +
		"network:\n  policy:\n    default: deny\n    allow:\n      - " + allowedNetworkHost + "\n" +
		"providers:\n  " + testProviderName + ":\n    network:\n      allow:\n" +
		"        - " + providerNetworkHost + "\n"
	require.NoError(t, os.WriteFile(filePath, []byte(contents), 0o600))

	configuration, err := Load(filePath)

	require.NoError(t, err)
	require.NotNil(t, configuration.Network.Policy)
	assert.Equal(t, networkpolicy.DefaultDeny, configuration.Network.Policy.Default)
	assert.Equal(t, []string{allowedNetworkHost}, configuration.Network.Policy.Allow)
	assert.Equal(
		t,
		[]string{providerNetworkHost},
		configuration.Providers[testProviderName].Network.Allow,
	)
	assert.Equal(
		t,
		[]string{allowedNetworkHost, providerNetworkHost},
		configuration.NetworkPolicyForProvider(testProviderName).Allow,
	)
}

func TestLoadRejectsMissingDockerfile(t *testing.T) {
	directory := t.TempDir()
	filePath := filepath.Join(directory, defaultYAMLFileName)
	contents := validConfigYAML + "prepare:\n  dockerfiles:\n    - " + additionalDockerfile + "\n"
	require.NoError(t, os.WriteFile(filePath, []byte(contents), 0o600))

	configuration, err := Load(filePath)

	assert.Equal(t, Config{}, configuration)
	require.ErrorIs(t, err, fs.ErrNotExist)
	assert.ErrorContains(t, err, "config prepare Dockerfiles")
}

func TestLoadRejectsMissingProviderMountSource(t *testing.T) {
	directory := t.TempDir()
	filePath := filepath.Join(directory, defaultYAMLFileName)
	contents := validConfigYAML + "providers:\n  " + testProviderName + ":\n    mounts:\n" +
		"      - source: " + providerMountSource + "\n        target: " + providerMountTarget + "\n"
	require.NoError(t, os.WriteFile(filePath, []byte(contents), 0o600))

	configuration, err := Load(filePath)

	assert.Equal(t, Config{}, configuration)
	require.ErrorIs(t, err, fs.ErrNotExist)
	assert.ErrorContains(t, err, "config provider \"claude\" mounts")
}

func TestLoadRejectsMissingMountSource(t *testing.T) {
	directory := t.TempDir()
	filePath := filepath.Join(directory, defaultYAMLFileName)
	require.NoError(t, os.WriteFile(filePath, []byte(validConfigWithMountYAML), 0o600))

	configuration, err := Load(filePath)

	assert.Equal(t, Config{}, configuration)
	assert.ErrorIs(t, err, fs.ErrNotExist)
}

func TestLoadExpandsMountSourceEnvironmentVariable(t *testing.T) {
	directory := t.TempDir()
	sourceDirectory := t.TempDir()
	t.Setenv(mountSourceEnvironment, sourceDirectory)
	filePath := filepath.Join(directory, defaultYAMLFileName)
	contents := validConfigYAML + "mounts:\n  - source: ${" + mountSourceEnvironment +
		"}\n    target: " + additionalMountTarget + "\n"
	require.NoError(t, os.WriteFile(filePath, []byte(contents), 0o600))

	configuration, err := Load(filePath)

	require.NoError(t, err)
	assert.Equal(t, sourceDirectory, configuration.Mounts[0].Source)
}

func TestLoadRejectsUnsetMountSourceEnvironmentVariable(t *testing.T) {
	directory := t.TempDir()
	t.Setenv(mountSourceEnvironment, "")
	filePath := filepath.Join(directory, defaultYAMLFileName)
	contents := validConfigYAML + "mounts:\n  - source: ${" + mountSourceEnvironment +
		"}\n    target: " + additionalMountTarget + "\n"
	require.NoError(t, os.WriteFile(filePath, []byte(contents), 0o600))

	configuration, err := Load(filePath)

	assert.Equal(t, Config{}, configuration)
	assert.ErrorContains(t, err, "environment variable \""+mountSourceEnvironment+"\" is not set")
}

func TestLoadReturnsErrorForMissingFile(t *testing.T) {
	configuration, err := Load(filepath.Join(t.TempDir(), "missing.yaml"))

	assert.Equal(t, Config{}, configuration)
	require.Error(t, err)
	assert.ErrorIs(t, err, fs.ErrNotExist)
}

func TestLoadReturnsErrorForDirectory(t *testing.T) {
	directory := t.TempDir()

	configuration, err := Load(directory)

	assert.Equal(t, Config{}, configuration)
	assert.Error(t, err)
}

func TestLoadDefaultReadsYAMLFile(t *testing.T) {
	directory := t.TempDir()
	require.NoError(
		t,
		os.WriteFile(filepath.Join(directory, defaultYAMLFileName), []byte(validConfigYAML), 0o600),
	)

	configuration, err := LoadDefault(directory)

	require.NoError(t, err)
	assert.Equal(t, validConfig, configuration)
}

func TestLoadDefaultReadsYMLFile(t *testing.T) {
	directory := t.TempDir()
	require.NoError(
		t,
		os.WriteFile(filepath.Join(directory, defaultYMLFileName), []byte(validConfigYAML), 0o600),
	)

	configuration, err := LoadDefault(directory)

	require.NoError(t, err)
	assert.Equal(t, validConfig, configuration)
}

func TestLoadDefaultReturnsNotFound(t *testing.T) {
	configuration, err := LoadDefault(t.TempDir())

	assert.Equal(t, Config{}, configuration)
	assert.ErrorIs(t, err, ErrNotFound)
}

func TestLoadDefaultReturnsMissingDockerfileError(t *testing.T) {
	directory := t.TempDir()
	filePath := filepath.Join(directory, defaultYAMLFileName)
	contents := validConfigYAML + "prepare:\n  dockerfiles:\n    - " + additionalDockerfile + "\n"
	require.NoError(t, os.WriteFile(filePath, []byte(contents), 0o600))

	configuration, err := LoadDefault(directory)

	assert.Equal(t, Config{}, configuration)
	require.ErrorIs(t, err, fs.ErrNotExist)
	assert.ErrorContains(t, err, "config prepare Dockerfiles")
}

func TestConfigValidateRequiresVersion(t *testing.T) {
	err := Config{}.Validate()

	assert.EqualError(t, err, "config version is required")
}

func TestConfigValidateRejectsUnsupportedVersion(t *testing.T) {
	configuration := validConfig
	configuration.Version++
	err := configuration.Validate()

	assert.EqualError(t, err, "unsupported config version 2")
}

func TestConfigValidateRequiresImageName(t *testing.T) {
	configuration := validConfig
	configuration.Image.Name = ""

	err := configuration.Validate()

	assert.EqualError(t, err, "config image name is required")
}

func TestConfigValidateRequiresImageTag(t *testing.T) {
	configuration := validConfig
	configuration.Image.Tag = ""

	err := configuration.Validate()

	assert.EqualError(t, err, "config image tag is required")
}

func TestConfigValidateRequiresNetworkAuditLogDirectory(t *testing.T) {
	configuration := validConfig
	configuration.Network.Audit = &AuditConfig{}

	err := configuration.Validate()

	assert.EqualError(t, err, "config network audit: log directory is required")
}

func TestConfigValidateRejectsInvalidNetworkAuditRetention(t *testing.T) {
	testCases := []struct {
		name      string
		want      string
		retention AuditRetention
	}{
		{
			name:      "negative max runs",
			retention: AuditRetention{MaxRuns: -1},
			want:      "config network audit: max runs must not be negative",
		},
		{
			name:      "invalid max age",
			retention: AuditRetention{MaxAge: "tomorrow"},
			want:      "config network audit: parse max age \"tomorrow\": time: invalid duration \"tomorrow\"",
		},
		{
			name:      "negative max age",
			retention: AuditRetention{MaxAge: "-1h"},
			want:      "config network audit: max age must not be negative",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			configuration := validConfig
			configuration.Network.Audit = &AuditConfig{
				LogDirectory: auditLogDirectory,
				Retention:    testCase.retention,
			}

			err := configuration.Validate()

			assert.EqualError(t, err, testCase.want)
		})
	}
}

func TestConfigValidateRejectsInvalidNetworkAuditRedaction(t *testing.T) {
	testCases := []struct {
		name      string
		want      string
		redaction AuditRedaction
	}{
		{
			name:      "missing header",
			redaction: AuditRedaction{Headers: []string{""}},
			want:      "config network audit: redact: headers: header 1 is required",
		},
		{
			name: "duplicate header",
			redaction: AuditRedaction{Headers: []string{
				auditRedactedHeader,
				"authorization",
			}},
			want: "config network audit: redact: headers: header \"authorization\" is duplicated",
		},
		{
			name:      "missing query parameter",
			redaction: AuditRedaction{QueryParameters: []string{""}},
			want:      "config network audit: redact: query parameters: query parameter 1 is required",
		},
		{
			name: "duplicate query parameter",
			redaction: AuditRedaction{QueryParameters: []string{
				auditRedactedQueryParam,
				auditRedactedQueryParam,
			}},
			want: "config network audit: redact: query parameters: query parameter \"access_token\" is duplicated",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			configuration := validConfig
			configuration.Network.Audit = &AuditConfig{
				LogDirectory: auditLogDirectory,
				Redact:       testCase.redaction,
			}

			err := configuration.Validate()

			assert.EqualError(t, err, testCase.want)
		})
	}
}

func TestConfigValidateRejectsInvalidNetworkPolicy(t *testing.T) {
	configuration := validConfig
	configuration.Network.Policy = &networkpolicy.Policy{Default: "block"}

	err := configuration.Validate()

	assert.EqualError(t, err, "config network policy: default must be \"allow\" or \"deny\"")
}

func TestConfigValidateRejectsProviderNetworkPolicyWithoutGlobalPolicy(t *testing.T) {
	configuration := validConfig
	configuration.Providers = map[string]ProviderConfig{
		testProviderName: {Network: networkpolicy.Additions{Allow: []string{allowedNetworkHost}}},
	}

	err := configuration.Validate()

	assert.EqualError(
		t,
		err,
		"config provider \"claude\" network policy requires config network policy",
	)
}

func TestConfigValidateRejectsInvalidMount(t *testing.T) {
	testCases := []struct {
		name  string
		mount Mount
		want  string
	}{
		{
			name:  "missing source",
			mount: Mount{Target: additionalMountTarget},
			want:  "config mount 1 source is required",
		},
		{
			name:  "missing target",
			mount: Mount{Source: additionalMountSource},
			want:  "config mount 1 target is required",
		},
		{
			name:  "relative target",
			mount: Mount{Source: additionalMountSource, Target: "docs"},
			want:  "config mount 1 target \"docs\" must be absolute",
		},
		{
			name:  "outside additional mounts",
			mount: Mount{Source: additionalMountSource, Target: "/workspace/AGENTS.md"},
			want: "config mount 1 target \"/workspace/AGENTS.md\" must be inside " +
				"\"" + AdditionalMountDirectory + "\"",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			configuration := validConfig
			configuration.Mounts = []Mount{testCase.mount}

			err := configuration.Validate()

			assert.EqualError(t, err, testCase.want)
		})
	}
}

func TestConfigValidateRejectsOverlappingMountTarget(t *testing.T) {
	configuration := validConfig
	configuration.Mounts = []Mount{
		{Source: additionalMountSource, Target: additionalMountTarget},
		{Source: "more-docs", Target: AdditionalMountDirectory + "/docs/../docs"},
	}

	err := configuration.Validate()

	assert.EqualError(
		t,
		err,
		"config mount 2 target \""+additionalMountTarget+"\" overlaps config mount 1 target \""+
			additionalMountTarget+"\"",
	)
}

func TestConfigValidateRejectsProviderMountTargetOverlap(t *testing.T) {
	configuration := validConfig
	configuration.Mounts = []Mount{{
		Source: additionalMountSource,
		Target: additionalMountTarget,
	}}
	configuration.Providers = map[string]ProviderConfig{
		testProviderName: {Mounts: []Mount{{
			Source: providerMountSource,
			Target: additionalMountTarget + "/instructions",
		}}},
	}

	err := configuration.Validate()

	assert.EqualError(
		t,
		err,
		"config provider \"claude\" mounts: config mount 2 target \""+additionalMountTarget+
			"/instructions\" overlaps config mount 1 target \""+additionalMountTarget+"\"",
	)
}

func TestConfigValidateRejectsEmptyDockerfilePath(t *testing.T) {
	configuration := validConfig
	configuration.Prepare.Dockerfiles = []string{""}

	err := configuration.Validate()

	assert.EqualError(t, err, "config prepare Dockerfiles: dockerfile 1 path is required")
}

func TestConfigMountsForProviderCombinesSharedAndProviderMounts(t *testing.T) {
	configuration := validConfig
	configuration.Mounts = []Mount{{
		Source: additionalMountSource,
		Target: additionalMountTarget,
	}}
	configuration.Providers = map[string]ProviderConfig{
		testProviderName: {Mounts: []Mount{{
			Source: providerMountSource,
			Target: providerMountTarget,
		}}},
		otherProviderName: {Mounts: []Mount{{
			Source: otherProviderMountSource,
			Target: otherProviderMountTarget,
		}}},
	}

	mounts, err := configuration.MountsForProvider(testProviderName)

	require.NoError(t, err)
	assert.Equal(t, []Mount{
		{Source: additionalMountSource, Target: additionalMountTarget},
		{Source: providerMountSource, Target: providerMountTarget},
	}, mounts)
}

func TestConfigDockerfilesForProviderCombinesSharedAndProviderDockerfiles(t *testing.T) {
	configuration := validConfig
	configuration.Prepare.Dockerfiles = []string{"shared-first", "shared-second"}
	configuration.Providers = map[string]ProviderConfig{
		testProviderName: {Dockerfiles: []string{"provider-first", "provider-second"}},
	}

	assert.Equal(
		t,
		[]string{"shared-first", "shared-second", "provider-first", "provider-second"},
		configuration.DockerfilesForProvider(testProviderName),
	)
}

func TestConfigValidateAllowsAdditionalMountTarget(t *testing.T) {
	configuration := validConfig
	configuration.Mounts = []Mount{{
		Source: additionalMountSource,
		Target: AdditionalMountDirectory + "/AGENTS.md",
	}}

	assert.NoError(t, configuration.Validate())
}

func TestMountIsReadOnlyDefaultsToTrue(t *testing.T) {
	readWrite := false

	assert.True(t, Mount{}.IsReadOnly())
	assert.False(t, Mount{ReadOnly: &readWrite}.IsReadOnly())
}

func TestImageReference(t *testing.T) {
	assert.Equal(t, exampleImageName+":1.0", Image{
		Name: exampleImageName,
		Tag:  "1.0",
	}.Reference())
	assert.Equal(t, exampleImageName+":1.0@sha256:abc", Image{
		Name:   exampleImageName,
		Tag:    "1.0",
		Digest: "sha256:abc",
	}.Reference())
}

func TestCreateWritesValidConfig(t *testing.T) {
	directory := t.TempDir()

	require.NoError(t, Create(directory, validConfig))

	configuration, err := Load(filepath.Join(directory, defaultYAMLFileName))
	require.NoError(t, err)
	assert.Equal(t, validConfig, configuration)
}
