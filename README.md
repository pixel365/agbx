# GONDON (formerly agbx)

Run coding agents in isolated, reproducible Docker project environments with
controlled mounts and observable HTTP(S) egress.

[![CI](https://github.com/pixel365/gondon/actions/workflows/go.yml/badge.svg?branch=main)](https://github.com/pixel365/gondon/actions/workflows/go.yml)
[Releases](https://github.com/pixel365/gondon/releases/latest) ·
[Security](.github/SECURITY.md) ·
[Contributing](CONTRIBUTING.md)

`gondon` runs coding agents in isolated Docker containers while
keeping the current project directory available as the agent workspace.

Supported providers are [Claude Code](https://docs.anthropic.com/en/docs/claude-code),
[Codex](https://learn.chatgpt.com/docs/codex/cli), and
[OpenCode](https://opencode.ai/docs/). The project is
intentionally small and configuration-driven, so additional providers and setup
steps can be added without changing the workflow.

## Why gondon?

- **Isolated workspace** — the host project and explicitly configured mounts
  are available to an agent inside its prepared container.
- **Reproducible tooling** — the configured base image, provider setup, and
  optional Dockerfile fragments determine the prepared environment.
- **Observable egress** — audit proxied HTTP(S) traffic or apply global and
  provider-specific hostname policies.

## Requirements

- Docker daemon available to the current user
- Go 1.27 or later when building from source

Release builds target Linux, macOS, and Windows on `amd64` and `arm64`. On
Windows, use Docker Desktop configured for Linux containers.

## Installation

Download the archive for your platform from
[GitHub Releases](https://github.com/pixel365/gondon/releases/latest), extract
it, and add the `gondon` binary to your `PATH`.

Or install the latest released version with Go:

```sh
go install github.com/pixel365/gondon@latest
```

Or build from source:

```sh
git clone https://github.com/pixel365/gondon.git
cd gondon
make build
```

The resulting binary is `./bin/gondon`.

Release archives include SHA-256 checksums, detached GPG signatures, and SPDX
SBOMs. See [release verification](.github/SECURITY.md#verifying-a-release).

## Quick start

From the root of the project you want an agent to work on:

```sh
gondon init
gondon check
gondon claude
gondon opencode
```

Replace `claude` with `codex` or `opencode` to start another provider.

`init` opens an interactive wizard that creates `.gondon.yaml`. It can select a
local Docker image, search Docker Hub, or accept an image reference manually.
For non-`latest` Docker Hub tags, the wizard resolves and stores the image
digest when possible.

The first provider launch builds its image from the configured base image. It
is cached locally; changing the base-image configuration or provider setup
creates a new prepared image automatically. Use `gondon prepare <provider>` to
prebuild it, or add `--force` to rebuild it explicitly. Use `gondon cache list`
to see the current project's prepared images and other GONDON images stored
locally. Images created by earlier GONDON versions remain visible as legacy or
unattributed until they are prepared or launched again.

Use `gondon cache prune` to review historical images that are no longer current
for any known project. It only reports candidates by default; pass `--apply`
to remove them. Unattributed images are never removed automatically.

### Built-in tools

Prepared provider images include a portable command-line toolbox in addition to
the selected base image: `rg` and `fd` for search; `jq` and `yq` for structured
data; Python 3 with `uv`; `git`, `make`, Node.js, npm, and
[RTK](https://github.com/rtk-ai/rtk);
and `shellcheck`, `ip`, `ss`, `lsof`, `nc`, `rsync`, `zip`, `unzip`, and `tar`.
Use Dockerfile fragments when a project needs additional language runtimes,
SDKs, databases, or other specialized tools.

By default, a provider command starts its prepared image interactively. The
current directory is mounted read-write at a stable, configuration-specific path
below `/workspace`; provider authentication state is shared between projects
under `${XDG_DATA_HOME:-~/.local/share}/gondon/providers`. A provider and the
commands it executes can read all files available to its container user,
including its shared provider state and authentication data.

## Configuration

By default, `gondon` reads `.gondon.yaml` or `.gondon.yml` from the current
directory. Pass an explicit configuration file with `--config`:

```sh
gondon --config /path/to/project/.gondon.yaml check
```

Print the effective configuration after merging user defaults and project
settings:

```sh
gondon config
gondon config --verbose
gondon --config /path/to/project/.gondon.yaml config
```

The command writes YAML to standard output without connecting to Docker.
Paths are expanded to absolute paths relative to their original configuration
files. Provider `env` lists contain variable names; their values are not printed.
The selected configuration must be valid, and referenced mount sources and
Dockerfile fragments must exist, just as when starting a provider.

Use `--verbose` (`-v`) to prepend YAML comments showing which global settings
were overridden locally, including their original global and local values.
Mount overrides are identified by their normalized `target`. Clearing inherited
settings with empty lists or `null` is also reported. New project-only settings
and identical values are omitted from the report; paths are compared after
expansion relative to their original files. The effective YAML follows the
comments and can still be parsed normally. With no overrides, the output says
so explicitly.

### User defaults

An optional user configuration is loaded from `gondon/config.yaml` inside the
OS user configuration directory. On Linux this is
`${XDG_CONFIG_HOME:-~/.config}/gondon/config.yaml`. If the file is absent, only
the project configuration is used. An existing user configuration must be
readable and contain valid YAML.

The user configuration supplies defaults; the project configuration (including
one selected with `--config`) is applied afterwards. A project file is always
required. The user file may contain only the settings to share across projects:

```yaml
mounts:
  - source: ${HOME}/.agents/skills
    target: /gondon/.agents/skills
providers:
  claude:
    mounts:
      - source: ${HOME}/.claude/CLAUDE.md
        target: /gondon/CLAUDE.md
  opencode:
    mounts:
      - source: ${HOME}/.config/opencode/opencode.json
        target: /gondon/opencode/opencode.json
```

Mappings are merged recursively, including providers with the same name. Local
scalar values and lists replace inherited values, including explicit `false`,
`0`, empty strings, and empty lists. `null` clears an inherited section.
The `image` section is replaced as a whole so a different image cannot inherit
an unrelated digest; specify both `name` and `tag` when overriding it.

Mount lists are combined within each shared or provider section. A local mount
replaces the entire inherited mount with the same normalized `target`; other
mounts are retained. Use `mounts: []` to clear that section's inherited mounts.
Overlapping targets remain errors. Relative paths in either file are resolved
from that file's directory. Only the resulting configuration's paths need to
exist; overridden paths are not checked.

### Project configuration

The minimal configuration selects the base image used to prepare a provider:

```yaml
version: 1
image:
  name: golang
  tag: 1.27.0-alpine3.24
  digest: sha256:4c9fe60190a2a3350ddc51de80d0224b8a6698d12bdfc999fee45ea9d6c46dbc
```

Use a digest to pin a non-`latest` image reproducibly. The digest is optional;
an image without it is referenced by name and tag.

### Dockerfile fragments

Extend a prepared image with Dockerfile fragments. Paths are resolved relative
to the configuration file and may use `${NAME}` environment variables. Shared
fragments run in listed order for every provider; provider fragments run after
them only for that provider.

```yaml
prepare:
  dockerfiles:
    - ${HOME}/.config/gondon/dockerfiles/tools.Dockerfile
    - ./docker/gondon.Dockerfile

providers:
  claude:
    dockerfiles:
      - ./docker/gondon-claude.Dockerfile
```

Each fragment is appended after the runtime and provider Dockerfiles. Use
instructions such as `RUN`, `ENV`, `LABEL`, `USER`, and `WORKDIR`. Do not use
`FROM`, `COPY`, or `ADD`: custom files are not included in the Docker build
context. Changing a fragment creates a new prepared image.

Image preparation requires BuildKit in the selected Docker Engine. GONDON
selects it through the Engine API; no separate Buildx installation is needed.
Built-in package installation uses persistent caches for apt, apk, and npm.
The apt and apk caches are separated by base-image reference and architecture
and locked during installation. Cache contents stay in the builder rather
than the resulting image and may be removed by BuildKit garbage collection.

Cache mounts apply only to the `RUN` instruction that declares them. Add them
explicitly to fragments that install additional packages, for example:

```dockerfile
RUN --mount=type=cache,id=gondon-npm,target=/root/.npm \
    npm install --global --cache /root/.npm typescript@5.9.3

RUN --mount=type=cache,target=/root/.cache/uv \
    UV_LINK_MODE=copy uv pip install --system ruff==0.14.10
```

For apt fragments, mount `/var/cache/apt` and `/var/lib/apt/lists` with
`sharing=locked`, run `apt-get update` before installation, and retain the cache
contents. For apk, mount `/var/cache/apk` with `sharing=locked` and use
`apk --cache-dir /var/cache/apk --update-cache add ...` instead of `--no-cache`.
Use the built-in IDs `gondon-apt-${BASE_IMAGE}-${TARGETARCH}`,
`gondon-apt-lists-${BASE_IMAGE}-${TARGETARCH}`, and
`gondon-apk-${BASE_IMAGE}-${TARGETARCH}` to reuse those caches.
These paths assume a root build user; fragments using `USER` must select
appropriate cache paths and ownership. Builds must also succeed with empty
caches. Changing a fragment preserves reusable preceding layers; a cache mount
reduces downloads when its installation instruction actually runs again.

### Additional mounts

Additional host paths can be mounted beneath `/gondon` in the container. A mount
may apply to every provider or only to one provider. Sources must already exist.
Relative sources are resolved from the configuration file's directory, and
environment variables use `${NAME}` syntax.

```yaml
version: 1
image:
  name: golang
  tag: 1.27.0-alpine3.24

mounts:
  - source: ./docs
    target: /gondon/docs
    read_only: true
  - source: ${HOME}/.agents/skills
    target: /gondon/.agents/skills
    read_only: true

providers:
  claude:
    mounts:
      - source: ${HOME}/.claude/CLAUDE.md
        target: /gondon/CLAUDE.md
        read_only: true
      - source: ${HOME}/.claude/skills
        target: /gondon/.claude/skills
        read_only: true
  opencode:
    mounts:
      - source: ${HOME}/.config/opencode/opencode.json
        target: /gondon/opencode/opencode.json
        read_only: true
```

For Claude Code, any configured additional mount makes `/gondon` available as an
additional working directory. This lets Claude discover mounted instructions
and skills. Provider-specific mounts are combined with shared mounts only for
that provider.

For Codex, `/gondon` is passed through `--add-dir`. Codex runs with
`danger-full-access` inside the GONDON container because its nested
`bubblewrap` sandbox requires user namespaces that are not available in every
Docker environment. The GONDON container remains the security boundary and
enforces the configured read-only mount permissions.

On the first `gondon codex`, Codex uses device authentication: open the
displayed link on the host and enter its one-time code. This avoids the browser
redirect callback being sent into the container. Explicit `login` and `logout`
commands remain available through `gondon codex <command>`.

For OpenCode 2, mount an external configuration at `/gondon/opencode/opencode.json`
or `/gondon/opencode/opencode.jsonc`. The launcher selects it through
`OPENCODE_CONFIG`; `.json` takes precedence when both exist. Project configuration
keeps OpenCode's normal discovery and precedence. API keys can be supplied in the
mounted configuration or through `{file:...}` references to separately mounted
files; relative paths resolve from the configuration's directory. Account sign-in
is available through `gondon opencode auth login`.

For a new OpenCode provider home, the launcher disables the shared background
service through `service.json`, so commands use private servers inside their
containers. An existing `service.json` is preserved. Automatic CLI updates are
disabled; rebuilding the prepared image installs the pinned version.

Arguments after a provider name are passed through unchanged, including flags:

```sh
gondon claude --dangerously-skip-permissions
gondon codex --no-alt-screen
```

For a one-off prompt, use each provider's non-interactive mode. Codex also
accepts an initial prompt in its interactive mode:

```sh
gondon claude -p "describe this project"
gondon codex "describe this project"
gondon codex exec "describe this project"
gondon opencode run "describe this project"
```

Use `gondon help <provider>` for launcher help. Global flags remain before the
provider name, for example `gondon --config /path/to/.gondon.yaml claude`.

`read_only` defaults to `true`. Mount targets must be absolute paths within
`/gondon`; overlapping targets are rejected.

### Environment variables

List host environment variable names under `providers.<name>.env` to forward
their current values when starting that provider:

```yaml
providers:
  <provider>:
    env:
      - API_KEY
      - API_BASE_URL
```

Replace `<provider>` with the provider name and export the listed variables in
the shell that starts GONDON. Their values are read on every launch and forwarded
to the selected provider's container. Unset variables cause an error; explicitly
empty values are preserved. Values are not stored in the configuration or
prepared images. GONDON-managed variables, such as `HOME` and active network proxy
settings, cannot be overridden.

### Network policy

`network.policy` controls HTTP(S) and WebSocket egress through the isolated
network proxy. A policy requires an explicit default action. Rules are exact
hostnames or `*.` subdomain patterns; ports other than `80` and `443` are
always denied. Literal IP destinations are also denied whenever a policy is
active. `deny` wins over `allow` at both configuration levels.

```yaml
network:
  policy:
    default: deny
    allow:
      - github.com
    deny:
      - telemetry.example.com

providers:
  claude:
    network:
      allow:
        - api.anthropic.com
```

Global rules apply to every provider. A provider can add `allow` and `deny`
rules, but cannot change the global default or override a global denial. The
example permits Claude's HTTPS and WSS connections to `api.anthropic.com`, as
well as `github.com`, while denying telemetry. Provider network rules require a
global `network.policy`.

When no policy is configured, networking keeps its existing behavior. Policy
enforcement is performed by the HTTP(S) proxy; it does not claim to be a
general-purpose firewall for protocols that do not use the proxy, DNS, or QUIC.

### Learn network destinations

Use `network learn` to run a provider with temporary audit logging and print a
suggested provider allowlist after the provider exits:

```sh
gondon network learn claude
```

The command intentionally ignores the configured network policy while learning,
so it can observe all HTTP(S) and WebSocket destinations. It applies configured
`network.audit.redact` settings, removes its temporary flow files after reading
them, and never changes `.gondon.yaml`. If the provider exits with an error after
producing flows, the command still prints its suggestion and returns the
provider error.

The generated `providers.<name>.network.allow` snippet must be merged into a
configuration that already has a global policy. For a new restrictive policy,
start with:

```yaml
network:
  policy:
    default: deny
```

### Network audit

To capture outgoing HTTP(S) requests and responses, enable a network audit and
choose a host directory for its logs:

```yaml
network:
  audit:
    log_directory: ${HOME}/.local/state/gondon/network/logs/my-project
    retention:
      max_runs: 20
      max_age: 168h
    redact:
      headers:
        - Authorization
        - X-API-Key
      query_parameters:
        - access_token
        - api_key
```

`gondon` creates an isolated Docker network for the agent and starts an
intercepting proxy as its network peer. Every audited run gets a separate
timestamped subdirectory. The proxy records both an
incremental `flows.mitm` file and `flows.har` when the run ends. Its diagnostic
output is written to `proxy.log`. Its local CA is trusted only inside the agent
container; the private key is stored under
`${XDG_STATE_HOME:-~/.local/state}/gondon/network` with private permissions and
is mounted only into the proxy container.

`retention.max_runs` keeps the newest number of audited runs, while
`retention.max_age` deletes runs older than a Go duration. Either limit can be
omitted; `max_runs: 0` also disables the count limit. Cleanup happens when a
new audit starts and only considers timestamped run directories created by
`gondon`.

`redact.headers` replaces matching request-header values with `[REDACTED]`;
matching is case-insensitive. `redact.query_parameters` replaces matching
request query-parameter values; matching is exact. Both apply after the
request has been sent, before the flow is persisted in `flows.mitm` and
`flows.har`, so they do not change the request sent to the remote service.
Normal proxy flow output is disabled, so `proxy.log` is limited to proxy
diagnostics.

The first audited or policy-controlled run pulls the pinned `mitmproxy` image.
It also prepares a new provider image automatically when the current gondon
runtime requires one. Start with audit alone to inspect the actual destinations
used by a provider before adopting a strict `default: deny` policy.

## Commands

| Command                                          | Description                                                      |
| ------------------------------------------------ | ---------------------------------------------------------------- |
| `gondon init`                                    | Interactively create `.gondon.yaml` in the current directory.    |
| `gondon check [-v]`                              | Validate the configuration and check Docker daemon availability. |
| `gondon config [-v]`                             | Print the effective configuration; `-v` shows global overrides.  |
| `gondon prepare <provider> [--force]`            | Prebuild an image; `--force` rebuilds an existing one.           |
| `gondon cache list`                              | List prepared images associated with the current project.        |
| `gondon cache prune [--apply]`                   | Review or remove unused historical prepared images.              |
| `gondon network learn <provider> [arguments...]` | Observe destinations and print a suggested provider allowlist.   |
| `gondon <provider> [arguments...]`               | Start a provider, preparing its image when needed.               |
| `gondon version [-v]`                            | Print version metadata.                                          |

Run `gondon <command> --help` for built-in command options, or
`gondon help <provider>` for launcher help.

## Development

See [CONTRIBUTING.md](CONTRIBUTING.md) for contribution guidelines. The
Makefile provides common development commands; run `make help` to list them.

## Security model

GONDON configures provider containers with no-new-privileges; normal provider
runs also drop all Linux capabilities. A network-proxied provider starts as root
to install the network proxy's CA, then drops to the configured user and clears
all Linux capability sets before starting the agent.

The isolation model depends on the Docker daemon and the selected base image.
The agent can modify the current project and any configured writable mounts.
Network policy and audit apply to traffic sent through the HTTP(S) proxy; they
do not claim to govern DNS, QUIC, or other traffic that bypasses that proxy.

See [SECURITY.md](.github/SECURITY.md) for vulnerability reporting and release
verification instructions.
