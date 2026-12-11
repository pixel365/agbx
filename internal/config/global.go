package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"

	"go.yaml.in/yaml/v4"
)

// LoadWithGlobal applies the selected project file over the optional user configuration.
func LoadWithGlobal(filePath string) (Config, error) {
	directory, err := os.UserConfigDir()
	if err != nil {
		return Config{}, fmt.Errorf("get user config directory: %w", err)
	}
	globalPath := filepath.Join(directory, "gondon", "config.yaml")
	if _, err := os.Stat(globalPath); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return Load(filePath)
		}

		return Config{}, fmt.Errorf("inspect global config file %q: %w", globalPath, err)
	}

	origins := make(map[*yaml.Node]string)
	base, err := readConfigLayer(globalPath, origins)
	if err != nil {
		return Config{}, err
	}
	local, err := readConfigLayer(filePath, origins)
	if err != nil {
		return Config{}, err
	}
	merged := mergeConfigNodes(base, local)
	var configuration Config
	if err := merged.Decode(&configuration); err != nil {
		return Config{}, fmt.Errorf("decode merged config files %q and %q: %w", globalPath, filePath, err)
	}
	if err := configuration.Validate(); err != nil {
		return Config{}, fmt.Errorf("validate merged config files %q and %q: %w", globalPath, filePath, err)
	}
	if err := resolveLayerPaths(&configuration, merged, origins); err != nil {
		return Config{}, fmt.Errorf("resolve merged config files %q and %q: %w", globalPath, filePath, err)
	}

	return configuration, nil
}

// LoadDefaultWithGlobal retains the project file path for workspace and cache identity.
func LoadDefaultWithGlobal(directory string) (Config, string, error) {
	return loadDefaultWithPath(directory, LoadWithGlobal)
}

func readConfigLayer(filePath string, origins map[*yaml.Node]string) (*yaml.Node, error) {
	filePath = filepath.Clean(filePath)
	// #nosec G304 -- Configuration paths are selected by the user or the user config directory.
	contents, err := os.ReadFile(filePath)
	if err != nil {
		return nil, fmt.Errorf("read config file %q: %w", filePath, err)
	}
	// Let the YAML decoder reject duplicate keys and recursive or excessive aliases.
	var fields map[string]any
	if err := yaml.Unmarshal(contents, &fields); err != nil {
		return nil, fmt.Errorf("parse config file %q: %w", filePath, err)
	}
	var node yaml.Node
	if fields == nil {
		node.Kind = yaml.MappingNode
		node.Tag = "!!map"
	} else if err := yaml.Unmarshal(contents, &node); err != nil {
		return nil, fmt.Errorf("parse config file %q: %w", filePath, err)
	}
	expanded, err := expandConfigNode(&node)
	if err != nil {
		return nil, fmt.Errorf("expand config file %q: %w", filePath, err)
	}
	directory, err := filepath.Abs(filepath.Dir(filePath))
	if err != nil {
		return nil, fmt.Errorf("get config directory for %q: %w", filePath, err)
	}
	markConfigOrigins(expanded, directory, origins)

	return expanded, nil
}

func expandConfigNode(node *yaml.Node) (*yaml.Node, error) {
	if node.Kind == yaml.DocumentNode {
		return expandConfigNode(node.Content[0])
	}
	if node.Kind == yaml.AliasNode {
		return expandConfigNode(node.Alias)
	}
	expanded := *node
	expanded.Anchor = ""
	expanded.Content = make([]*yaml.Node, len(node.Content))
	for index, child := range node.Content {
		value, err := expandConfigNode(child)
		if err != nil {
			return nil, err
		}
		expanded.Content[index] = value
	}
	if node.Kind != yaml.MappingNode {
		return &expanded, nil
	}
	// Resolve merge keys after aliases, retaining scalar text without a serialization round trip.
	var fields map[string]yaml.Node
	if err := expanded.Decode(&fields); err != nil {
		return nil, err
	}
	names := make([]string, 0, len(fields))
	for name := range fields {
		names = append(names, name)
	}
	sort.Strings(names)
	expanded.Content = make([]*yaml.Node, 0, len(fields)*2)
	for _, name := range names {
		value := fields[name]
		key := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: name}
		expanded.Content = append(expanded.Content, key, &value)
	}

	return &expanded, nil
}

func markConfigOrigins(node *yaml.Node, directory string, origins map[*yaml.Node]string) {
	origins[node] = directory
	for _, child := range node.Content {
		markConfigOrigins(child, directory, origins)
	}
}

func mergeConfigNodes(base, local *yaml.Node) *yaml.Node {
	if base.Kind != yaml.MappingNode || local.Kind != yaml.MappingNode {
		return local
	}
	for index := 0; index < len(local.Content); index += 2 {
		key, value := local.Content[index], local.Content[index+1]
		previous := configField(base, key.Value)
		if previous == nil {
			base.Content = append(base.Content, key, value)

			continue
		}
		replacement := value
		switch key.Value {
		case "mounts":
			replacement = mergeMountNodes(previous, value)
		case "image":
			// An image override must not inherit a digest from a different image or tag.
		default:
			replacement = mergeConfigNodes(previous, value)
		}
		for previousIndex := 1; previousIndex < len(base.Content); previousIndex += 2 {
			if base.Content[previousIndex] == previous {
				base.Content[previousIndex] = replacement

				break
			}
		}
	}

	return base
}

func mergeMountNodes(base, local *yaml.Node) *yaml.Node {
	if base.Kind != yaml.SequenceNode || local.Kind != yaml.SequenceNode || len(local.Content) == 0 {
		return local
	}
	targets := make(map[string]struct{}, len(local.Content))
	for _, mount := range local.Content {
		if target := configField(mount, "target"); target != nil {
			targets[path.Clean(target.Value)] = struct{}{}
		}
	}
	merged := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	for _, mount := range base.Content {
		target := configField(mount, "target")
		if target != nil {
			if _, overridden := targets[path.Clean(target.Value)]; overridden {
				continue
			}
		}
		merged.Content = append(merged.Content, mount)
	}
	merged.Content = append(merged.Content, local.Content...)

	return merged
}

func configField(node *yaml.Node, names ...string) *yaml.Node {
	for _, name := range names {
		if node == nil || node.Kind != yaml.MappingNode {
			return nil
		}
		var field *yaml.Node
		for index := 0; index < len(node.Content); index += 2 {
			if node.Content[index].Value == name {
				field = node.Content[index+1]

				break
			}
		}
		node = field
	}

	return node
}

func resolveLayerPaths(configuration *Config, node *yaml.Node, origins map[*yaml.Node]string) error {
	if err := resolveLayerMounts(configuration.Mounts, configField(node, "mounts"), origins); err != nil {
		return fmt.Errorf("mounts: %w", err)
	}
	if err := resolveLayerDockerfiles(configuration.Prepare.Dockerfiles,
		configField(node, "prepare", "dockerfiles"), origins); err != nil {
		return fmt.Errorf("prepare Dockerfiles: %w", err)
	}
	for _, name := range configuration.providerNames() {
		provider := configuration.Providers[name]
		providerNode := configField(node, "providers", name)
		if err := resolveLayerMounts(provider.Mounts, configField(providerNode, "mounts"), origins); err != nil {
			return fmt.Errorf("provider %q mounts: %w", name, err)
		}
		if err := resolveLayerDockerfiles(provider.Dockerfiles,
			configField(providerNode, "dockerfiles"), origins); err != nil {
			return fmt.Errorf("provider %q Dockerfiles: %w", name, err)
		}
		configuration.Providers[name] = provider
	}
	directory := origins[configField(node, "network", "audit", "log_directory")]

	return configuration.resolveAuditLogDirectory(directory)
}

func resolveLayerMounts(mounts []Mount, node *yaml.Node, origins map[*yaml.Node]string) error {
	for index := range mounts {
		directory := origins[configField(node.Content[index], "source")]
		if err := resolveMountSources(mounts[index:index+1], directory); err != nil {
			return fmt.Errorf("mount %d: %w", index+1, err)
		}
	}

	return nil
}

func resolveLayerDockerfiles(dockerfiles []string, node *yaml.Node, origins map[*yaml.Node]string) error {
	for index := range dockerfiles {
		if err := resolveDockerfilePaths(dockerfiles[index:index+1], origins[node.Content[index]]); err != nil {
			return fmt.Errorf("dockerfile %d: %w", index+1, err)
		}
	}

	return nil
}
