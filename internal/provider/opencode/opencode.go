package opencode

import (
	_ "embed"

	"github.com/pixel365/gondon/internal/config"
	"github.com/pixel365/gondon/internal/provider"
)

const name = "opencode"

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
		Short: "Run OpenCode in the configured container",
		Long: "Run OpenCode in the prepared project environment. Arguments are passed " +
			"through unchanged to OpenCode. Mount opencode.json at /gondon/opencode/opencode.json " +
			"to use an external configuration. Place gondon global flags before the provider " +
			"name. Use gondon help opencode for launcher help, or gondon opencode --help for " +
			"OpenCode help inside the container.",
		Example: "  gondon opencode\n" +
			"  gondon opencode run \"Describe this project\"\n" +
			"  gondon opencode auth login",
	}
}

func (Provider) BuildRecipe(image config.Image) (provider.BuildRecipe, error) {
	return provider.NewBuildRecipe(image, dockerfile), nil
}

func (Provider) Command(args []string, _ []config.Mount) ([]string, error) {
	return append([]string{"gondon-opencode"}, args...), nil
}
