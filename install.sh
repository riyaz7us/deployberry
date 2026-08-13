#!/bin/bash

# DeployBerry Quick Installer Script

set -e

# Ensure the script is run as root
if [ "$EUID" -ne 0 ]; then
  echo "Error: This installer must be run as root (sudo)."
  exit 1
fi

echo "======================================"
echo "DeployBerry Quick Installer"
echo "======================================"
echo

# Determine architecture
ARCH=$(uname -m)
BINARY_URL="https://github.com/riyaz7us/deployberry/releases/latest/download/deployberry-linux-amd64"

if [ "$ARCH" != "x86_64" ]; then
  echo "Warning: Only x86_64 (amd64) architecture is officially pre-compiled."
  echo "Attempting to download default linux-amd64 binary..."
fi

TEMP_BIN="/tmp/deployberry_install_bin"

echo "Downloading the latest DeployBerry binary..."
curl -fsSL "$BINARY_URL" -o "$TEMP_BIN"
chmod +x "$TEMP_BIN"

INSTALL_CADDY=false

for arg in "$@"; do
    if [ "$arg" == "--install-caddy" ]; then
        INSTALL_CADDY=true
    fi
done

echo "Running DeployBerry system installer..."
"$TEMP_BIN" install

# Clean up installer temp binary
rm -f "$TEMP_BIN"

# Auto-register agent if environment variables are supplied
if [ -n "$DEPLOYBERRY_HOOK_ENDPOINT" ] && [ -n "$DEPLOYBERRY_TEMP_KEY" ]; then
  echo
  echo "Attempting agent auto-registration with orchestrator..."
  deployberry register-agent --hook-endpoint="$DEPLOYBERRY_HOOK_ENDPOINT" --temp-key="$DEPLOYBERRY_TEMP_KEY" ${DEPLOYBERRY_WHITELIST_IP:+--whitelist-ip="$DEPLOYBERRY_WHITELIST_IP"}
fi

if [ "$INSTALL_CADDY" = true ]; then
  echo
  echo "Installing Caddy Webserver Proxy..."
  deployberry install-caddy
fi

echo
echo "======================================"
echo "Setup Complete!"
echo "======================================"
echo "Next Step: Register an Administrator Account (or Agent)"
echo "Run the following command to register your admin user:"
echo "  sudo deployberry register <username> <password>"
echo
echo "Or for managed hosting auto-registration:"
echo "  sudo deployberry register-agent --hook-endpoint=<URL> --temp-key=<KEY> [--whitelist-ip=<IP>]"
echo
echo "Access your panel on: http://your-server-ip:7717"
echo "======================================"
