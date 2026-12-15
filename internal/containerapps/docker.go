package containerapps

// GetComposeCmd returns the compose command. Only the Compose v2 plugin is supported:
// the standalone docker-compose v1 reached end of life in 2023.
func GetComposeCmd() string {
	return "docker compose"
}
