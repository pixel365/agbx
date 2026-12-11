package codex

import (
	_ "embed"

	"github.com/pixel365/gondon/internal/config"
	"github.com/pixel365/gondon/internal/provider"
)

const (
	name          = "codex"
	loginCommand  = "login"
	logoutCommand = "logout"
	sandboxFlag   = "--sandbox"
	sandboxMode   = "danger-full-access"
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
		Short: "Run Codex in the configured container",
		Long: "Run Codex in the prepared project environment. Arguments are passed through " +
			"unchanged to Codex. Place gondon global flags before the provider name. Use gondon " +
			"help codex for launcher help, or gondon codex --help for Codex help inside the " +
			"container.",
		Example: "  gondon codex\n" +
			"  gondon codex \"Describe this project\"\n" +
			"  gondon codex login --device-auth",
	}
}

func (Provider) BuildRecipe(image config.Image) (provider.BuildRecipe, error) {
	return provider.NewBuildRecipe(image, dockerfile), nil
}

func (Provider) Command(args []string, mounts []config.Mount) ([]string, error) {
	command := []string{"gondon-codex"}
	if isAuthenticationCommand(args) {
		return append(command, args...), nil
	}

	command = append(command, sandboxFlag, sandboxMode)
	if len(mounts) > 0 {
		command = append(command, "--add-dir", config.AdditionalMountDirectory)
	}

	return append(command, args...), nil
}

func isAuthenticationCommand(args []string) bool {
	return len(args) > 0 && (args[0] == loginCommand || args[0] == logoutCommand)
}
