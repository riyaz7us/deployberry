#!/bin/bash
# Prepares a Linux or WSL machine for running DeployBerry from source with `make run`.
# It does the system part of `deployberry install` (see runInstall in shared/shell/cli.go), but
# installs no binary and no panel service. It can be run again at any time.
set -euo pipefail

ROOT_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
MANIFESTS_REPO="https://github.com/riyaz7us/deployberry-manifests.git"
ENV_FILE="/etc/deployberry/env.sh"
BASHRC="/home/panel_apps/.bashrc"

if [ "$(uname -s)" != "Linux" ]; then
    echo "Error: DeployBerry manages Linux services. Run this on Linux or inside WSL." >&2
    exit 1
fi

# The panel runs app commands with sudo, so it is needed even when you are root.
for tool in sudo curl git; do
    if ! command -v "$tool" >/dev/null; then
        echo "Error: '$tool' is required. Install it and run this script again." >&2
        exit 1
    fi
done

as_root() {
    if [ "$(id -u)" -eq 0 ]; then "$@"; else sudo "$@"; fi
}

default_env() {
    cat <<'EOF'
#!/bin/bash
export PATH="/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin:$PATH"
export PATH="/root/.config/composer/vendor/bin:/root/.local/bin:$PATH"
export UV_NO_BUILD_ISOLATION=1
EOF
}

echo "Setting up the app user..."
getent group www-data >/dev/null || as_root groupadd -r www-data
if id -u panel_apps >/dev/null 2>&1; then
    as_root usermod -s /bin/bash -aG www-data panel_apps
else
    as_root useradd --system --create-home --home-dir /home/panel_apps --shell /bin/bash -G www-data panel_apps
fi

echo "Setting up $ENV_FILE..."
as_root mkdir -p /etc/deployberry
# The panel creates this file with only a comment, and language installers add lines to it.
# Put the defaults first and keep what is there.
if ! grep -qs UV_NO_BUILD_ISOLATION "$ENV_FILE"; then
    existing=$(cat "$ENV_FILE" 2>/dev/null || true)
    { default_env; echo "$existing"; } | as_root tee "$ENV_FILE" >/dev/null
fi
as_root chmod 644 "$ENV_FILE"

if ! as_root grep -qsF "source $ENV_FILE" "$BASHRC"; then
    echo "source $ENV_FILE 2>/dev/null" | as_root tee -a "$BASHRC" >/dev/null
    as_root chown panel_apps:panel_apps "$BASHRC"
fi

# In development the app catalog is read from this folder instead of GitHub.
if [ ! -e "$ROOT_DIR/deployberry-manifests" ]; then
    echo "Downloading the app manifests..."
    git clone "$MANIFESTS_REPO" "$ROOT_DIR/deployberry-manifests"
fi

# The Go build embeds ui/dist, which is not in git.
mkdir -p "$ROOT_DIR/ui/dist"
if [ -z "$(ls -A "$ROOT_DIR/ui/dist")" ]; then
    echo "Placeholder" > "$ROOT_DIR/ui/dist/placeholder.txt"
fi

# If oxmgr was installed before the app user existed, its service could not start.
if [ -d /run/systemd/system ] && [ -f /etc/systemd/system/deployberry-oxmgr.service ] &&
    ! systemctl is-active --quiet deployberry-oxmgr; then
    echo "Starting the oxmgr service..."
    as_root systemctl restart deployberry-oxmgr
fi

if ! as_root sudo -u panel_apps -H bash -c "source $ENV_FILE"; then
    echo "Error: commands cannot be run as panel_apps." >&2
    exit 1
fi

echo "Development setup is complete. Start the panel with: make run"
