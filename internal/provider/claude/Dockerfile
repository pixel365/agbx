# renovate: datasource=npm depName=@anthropic-ai/claude-code
ARG CLAUDE_VERSION=2.1.346

RUN --mount=type=cache,id=gondon-npm,target=/root/.npm \
    npm install --global --cache /root/.npm @anthropic-ai/claude-code@${CLAUDE_VERSION}

ENV DISABLE_AUTOUPDATER=1 \
    CLAUDE_CODE_ADDITIONAL_DIRECTORIES_CLAUDE_MD=1 \
    USE_BUILTIN_RIPGREP=0

RUN printf '%s\n' \
        '#!/bin/bash' \
        'set -eu' \
        'mkdir -p "$HOME/.claude"' \
        'if [ ! -f "$HOME/.claude/settings.json" ]; then' \
        '    rtk init --global --hook-only --auto-patch' \
        'fi' \
        'exec claude "$@"' \
        > /usr/local/bin/gondon-claude && \
    chmod 0755 /usr/local/bin/gondon-claude
