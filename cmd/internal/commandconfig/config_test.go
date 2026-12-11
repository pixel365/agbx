package commandconfig

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoadWithPathAppliesGlobalDefaults(t *testing.T) {
	for _, fileName := range []string{".gondon.yaml", ".gondon.yml", ".agbx.yaml", "selected.yaml"} {
		t.Run(fileName, func(t *testing.T) {
			userDirectory := t.TempDir()
			t.Setenv("XDG_CONFIG_HOME", userDirectory)
			t.Setenv("HOME", userDirectory)
			t.Setenv("AppData", userDirectory)
			userConfigDirectory, err := os.UserConfigDir()
			require.NoError(t, err)
			globalDirectory := filepath.Join(userConfigDirectory, "gondon")
			require.NoError(t, os.MkdirAll(globalDirectory, 0o700))
			require.NoError(t, os.WriteFile(filepath.Join(globalDirectory, "config.yaml"), []byte(`providers:
  claude:
    env: [GLOBAL_KEY]
  codex:
    env: [CODEX_KEY]
`), 0o600))
			directory := t.TempDir()
			filePath := filepath.Join(directory, fileName)
			require.NoError(t, os.WriteFile(filePath, []byte(`version: 1
image:
  name: example/image
  tag: latest
providers:
  claude:
    env: [LOCAL_KEY]
`), 0o600))
			cmd := &cobra.Command{Use: "gondon"}
			cmd.PersistentFlags().String(configFlag, "", "")
			if fileName == "selected.yaml" {
				require.NoError(t, cmd.PersistentFlags().Set(configFlag, filePath))
			} else {
				t.Chdir(directory)
			}

			loaded, err := LoadWithPath(cmd)

			require.NoError(t, err)
			assert.Equal(t, filePath, loaded.FilePath)
			assert.Equal(t, []string{"LOCAL_KEY"}, loaded.Configuration.Providers["claude"].Env)
			assert.Equal(t, []string{"CODEX_KEY"}, loaded.Configuration.Providers["codex"].Env)
		})
	}
}
