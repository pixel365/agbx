package claude

import (
	_ "embed"

	"github.com/pixel365/gondon/internal/config"
	"github.com/pixel365/gondon/internal/provider"
)

const (
	name = "claude"
)

//go:embed Dockerfile
var dockerfile string

type Provider struct{}

func New() Provider {
	return Provider{}
}

func (Provider) Name() string {
	return name
}

func (Provider) Help() provider.Help {
	return provider.Help{
		Short: "Run Claude Code in the configured container",
		Long: "Run Claude Code in the prepared project environment. Arguments are passed " +
			"through unchanged to Claude Code. Place gondon global flags before the provider " +
			"name. Use gondon help claude for launcher help, or gondon claude --help for Claude " +
			"Code help inside the container.",
		Example: "  gondon claude\n" +
			"  gondon claude -p \"Review the current changes\"\n" +
			"  gondon --config /path/to/.gondon.yaml claude",
	}
}

func (Provider) BuildRecipe(image config.Image) (provider.BuildRecipe, error) {
	return provider.NewBuildRecipe(image, dockerfile), nil
}

func (Provider) Command(args []string, mounts []config.Mount) ([]string, error) {
	command := []string{"gondon-claude"}
	if len(mounts) > 0 {
		command = append(command, "--add-dir", config.AdditionalMountDirectory)
	}

	return append(command, args...), nil
}
