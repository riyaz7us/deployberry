# DeployBerry™ - Simple Application & Server Control Panel

<img src="ui/public/newlogo.svg" alt="DeployBerry Logo" width="240" />

DeployBerry™ is an easy-to-use control panel for running apps on your server as Docker containers. Pick an app from the registry or bring your own image or compose file, and DeployBerry starts it, puts it behind Caddy with HTTPS on your domain, and lets you manage it from the browser.

<img src="ui/public/screenshot.png" alt="DeployBerry Dashboard Screenshot" />

> **Native apps:** Running apps directly on the host (language runtimes, system databases, process managers) is no longer developed. The last version with that support is kept on the [`legacy/native`](https://github.com/riyaz7us/deployberry/tree/legacy/native) branch and the `v1-native-final` tag, and receives critical fixes only.

---

## 🎯 Features

- **Docker Apps**: Deploy templates from the registry, a custom image, a compose file or a Git repository.
- **Automatic HTTPS**: Each app's domain is proxied through Caddy, which obtains certificates for you.
- **Unified & Pluggable**: Run as a complete server panel or compile it as an agent that offers the same API to an orchestrator, without the UI.
- **Dynamic Action Buttons**: Commands defined in an app's template (like clearing cache) show up as dashboard buttons.
- **Backup and Restore**: Back up an app's files, volumes and databases, on the server and on S3-compatible storage, by hand or on a schedule, and go back with one click.
- **Live Status**: See which containers run, whether they are healthy, and their CPU and memory use.
- **File Manager and Firewall**: Browse and edit server files and manage firewall rules from the dashboard.

---

## 🚀 Quick Install

To install DeployBerry on your Linux server, run the quick install script as root:

```bash
curl -fsSL https://raw.githubusercontent.com/riyaz7us/deployberry/master/install.sh | sudo bash
```

> **Note for Container Orchestrators:** You can append `--install-caddy` to automatically install the Caddy webserver proxy (as a Docker container) during setup: `... | sudo bash -s -- --install-caddy`

This script will automatically:
1. Set up the panel directories and isolated environment.
2. Install the `deployberry` executable.
3. Register the systemd service to keep the panel running in the background.
4. Instruct you to register your admin account using `deployberry register`.

---

## 💻 CLI Commands

Once installed, you can use the `deployberry` CLI command in your terminal to manage the panel:

| Command | Description | Example |
| :--- | :--- | :--- |
| `install` | Sets up system paths, directories, and background services. | `sudo deployberry install` |
| `install-caddy` | Manually installs the Caddy webserver proxy via the panel API logic. | `sudo deployberry install-caddy` |
| `register` | Registers a new panel administrator account. | `sudo deployberry register admin mypassword` |
| `register-agent` | Registers DeployBerry as a managed hosting agent with an Orchestrator. | `sudo deployberry register-agent --hook-endpoint=https://api.provider.com/v1/agent/register --temp-key=KEY` |
| `revoke-agent` | Cancels the Orchestrator's token and connection until `register-agent` is run again. | `sudo deployberry revoke-agent` |
| `status` | Checks if the background panel service is active. | `deployberry status` |
| `start` / `stop` / `restart` | Restarts, starts, or stops the panel daemon. | `sudo deployberry restart` |
| `logs` | Streams the real-time runtime log output of the panel. | `deployberry logs` |
| `exec` | Safely executes commands inside the isolated app user environment. | `deployberry exec composer install` |
| `uninstall` | Completely removes DeployBerry binaries and configs. | `sudo deployberry uninstall` |

---

## 🛠️ Usage

### Registering Admin & Logging In
Once the installation script completes, register your administrator user:
```bash
sudo deployberry register admin mypassword
```
Access your panel at `http://your-server-ip:7717`.

> 💡 **Cloud Providers & Orchestrator Mode:** If you are integrating DeployBerry into a managed hosting environment or cloud orchestration platform, refer to the [developer.md](developer.md#%EF%B8%8F-orchestrator-mode-agent-auto-registration) documentation for cloud-init and first-boot agent auto-registration instructions.

### Hosting Applications & Websites
1. Install Caddy from the **Caddy Manager** page (or run `sudo deployberry install-caddy`). Docker is installed automatically with the first app.
2. Open the **App Registry** page and pick a template, or deploy a custom image, compose file or Git repository.
3. Enter your domain and the app's settings, and click **Install**.
4. Start, stop, update and read the logs of your apps from the **Applications** page.

---

## 📖 Developer Documentation & Manual Builds

If you want to manually build DeployBerry from source, configure modular build tags, or inspect the REST API endpoints, please check:
👉 **[developer.md](developer.md)**

---

## 📋 Implementation Roadmap

### **Phase 1: Core System (COMPLETED)**
- [x] Docker Compose app templates and custom container deployments.
- [x] Caddy reverse proxy with automatic HTTPS.
- [x] Web-based file manager and firewall.
- [x] Separate orchestrator agent binary (`cmd/deployberry-agent`).

### **Phase 2: Docker Enhancements (IN PROGRESS)**
- [x] Docker Engine API client with live container status, CPU and memory use.
- [x] Backup and restore of app files, volumes and databases, on the server and on S3.
- [x] Scheduled backups with separate retention on the server and on S3.
- [ ] Live logs and event history of containers.
- [ ] Templates for security, backup and observability tools (CrowdSec, restic, Uptime Kuma, Netdata).

---

## 🤝 Contributing

We welcome new app templates and panel improvements:
1. Fork this repository.
2. Add container app templates to the `containerapps` folder of the [deployberry-manifests](https://github.com/riyaz7us/deployberry-manifests) repository.
3. Submit a pull request.

---

## 🏆 Goal

DeployBerry aims to stay **small and easy to maintain**. Apps run in containers, so their runtimes and dependencies come with their images and the panel needs no per-distribution install scripts. New apps are added as templates, without code changes. 🚀
