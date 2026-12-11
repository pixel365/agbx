package commandconfig

import (
	"fmt"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/pixel365/gondon/internal/config"
)

const configFlag = "config"

type LoadedConfig struct {
	FilePath      string
	Overrides     []config.Override
	Configuration config.Config
}

func Load(cmd *cobra.Command) (config.Config, error) {
	loadedConfig, err := LoadWithPath(cmd)
	if err != nil {
		return config.Config{}, err
	}

	return loadedConfig.Configuration, nil
}

func LoadWithPath(cmd *cobra.Command) (LoadedConfig, error) {
	if !cmd.Root().PersistentFlags().Changed(configFlag) {
		configuration, filePath, overrides, err := config.LoadDefaultWithGlobalReport(".")
		if err != nil {
			return LoadedConfig{}, err
		}

		return LoadedConfig{Configuration: configuration, FilePath: filePath, Overrides: overrides}, nil
	}

	configFile, err := cmd.Root().PersistentFlags().GetString(configFlag)
	if err != nil {
		return LoadedConfig{}, fmt.Errorf("get config flag: %w", err)
	}
	configuration, overrides, err := config.LoadWithGlobalReport(configFile)
	if err != nil {
		return LoadedConfig{}, err
	}
	filePath, err := filepath.Abs(configFile)
	if err != nil {
		return LoadedConfig{}, fmt.Errorf("get absolute config path %q: %w", configFile, err)
	}

	return LoadedConfig{
		Configuration: configuration,
		FilePath:      filepath.Clean(filePath),
		Overrides:     overrides,
	}, nil
}
