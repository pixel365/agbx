# renovate: datasource=npm depName=@openai/codex
ARG CODEX_VERSION=0.175.0

RUN --mount=type=cache,id=gondon-npm,target=/root/.npm \
    npm install --global --cache /root/.npm @openai/codex@${CODEX_VERSION}

RUN printf '%s\n' \
        '#!/bin/bash' \
        'set -eu' \
        'mkdir -p "$HOME/.codex"' \
        'if [ "${1:-}" = "login" ] || [ "${1:-}" = "logout" ]; then' \
        '    exec codex "$@"' \
        'fi' \
        'if ! codex login status > /dev/null 2>&1; then' \
        '    codex login --device-auth' \
        'fi' \
        'exec codex "$@"' \
        > /usr/local/bin/gondon-codex && \
    chmod 0755 /usr/local/bin/gondon-codex
