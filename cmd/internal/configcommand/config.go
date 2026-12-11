package configcommand

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
	"go.yaml.in/yaml/v4"

	"github.com/pixel365/gondon/cmd/internal/commandconfig"
	"github.com/pixel365/gondon/internal/config"
)

func NewConfigCommand() *cobra.Command {
	var verbose bool
	cmd := &cobra.Command{
		Use:   "config",
		Short: "Print the effective configuration",
		Long: "Print the effective gondon configuration as YAML after applying the project " +
			"configuration over optional user defaults. Paths are resolved to absolute paths. " +
			"Environment variable lists contain names, not their values. Docker is not required. " +
			"Use --verbose to show local overrides of global settings as YAML comments.",
		Example: "  gondon config\n" +
			"  gondon config --verbose\n" +
			"  gondon --config /path/to/.gondon.yaml config",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			loaded, err := commandconfig.LoadWithPath(cmd)
			if err != nil {
				return err
			}
			contents, err := yaml.Marshal(loaded.Configuration)
			if err != nil {
				return fmt.Errorf("marshal config: %w", err)
			}
			if verbose {
				report, err := overrideComments(loaded.Overrides)
				if err != nil {
					return fmt.Errorf("format config overrides: %w", err)
				}
				contents = append([]byte(report), contents...)
			}
			if _, err := cmd.OutOrStdout().Write(contents); err != nil {
				return fmt.Errorf("write config: %w", err)
			}

			return nil
		},
	}
	cmd.Flags().BoolVarP(&verbose, "verbose", "v", false, "Show local overrides of global settings")

	return cmd
}

func overrideComments(overrides []config.Override) (string, error) {
	var comments strings.Builder
	if len(overrides) == 0 {
		return "# No global settings were overridden.\n", nil
	}
	appendComment(&comments, "Local overrides of global configuration:")
	for _, override := range overrides {
		appendComment(&comments, override.Path+":")
		for _, value := range []struct {
			node  *yaml.Node
			label string
		}{{override.Global, "global"}, {override.Local, "local"}} {
			contents, err := yaml.Marshal(value.node)
			if err != nil {
				return "", err
			}
			appendComment(&comments, "  "+value.label+":")
			for line := range strings.SplitSeq(strings.TrimSuffix(string(contents), "\n"), "\n") {
				appendComment(&comments, "    "+line)
			}
		}
	}

	return comments.String(), nil
}

func appendComment(comments *strings.Builder, value string) {
	for line := range strings.SplitSeq(value, "\n") {
		comments.WriteString("# ")
		comments.WriteString(line)
		comments.WriteString("\n")
	}
}
