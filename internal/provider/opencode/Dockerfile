# renovate: datasource=npm depName=@opencode/cli
ARG OPENCODE_VERSION=2.5.1

RUN --mount=type=cache,id=gondon-npm,target=/root/.npm \
    npm install --global --cache /root/.npm @opencode/cli@${OPENCODE_VERSION}

ENV OPENCODE_DISABLE_AUTOUPDATE=1

RUN printf '%s\n' \
        '#!/bin/bash' \
        'set -eu' \
        'config_directory="${XDG_CONFIG_HOME:-$HOME/.config}/opencode"' \
        'mkdir -p "$config_directory"' \
        'if [ ! -e "$config_directory/service.json" ]; then' \
        '    printf "{\"disabled\":true}\n" > "$config_directory/service.json"' \
        'fi' \
        'for config in /gondon/opencode/opencode.json /gondon/opencode/opencode.jsonc; do' \
        '    if [ -f "$config" ]; then' \
        '        export OPENCODE_CONFIG="$config"' \
        '        break' \
        '    fi' \
        'done' \
        'exec opencode "$@"' \
        > /usr/local/bin/gondon-opencode && \
    chmod 0755 /usr/local/bin/gondon-opencode
