package containerapps

import (
	"sort"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

// PortSpec parses short or long compose port definitions directly from YAML AST
type PortSpec struct {
	HostPort      int
	ContainerPort int
}

// UnmarshalYAML strictly unmarshals scalar ("8080:80") or mapping ({published: 8080, target: 80}) port syntax
func (p *PortSpec) UnmarshalYAML(value *yaml.Node) error {
	switch value.Kind {
	case yaml.ScalarNode:
		p.HostPort, p.ContainerPort = parsePortString(value.Value)
	case yaml.MappingNode:
		var longForm struct {
			Target    int `yaml:"target"`
			Published int `yaml:"published"`
		}
		if err := value.Decode(&longForm); err == nil {
			p.HostPort = longForm.Published
			p.ContainerPort = longForm.Target
		}
	}
	return nil
}

var (
	dbKeywords    = []string{"db", "database", "postgres", "mysql", "mariadb", "redis", "mongo", "memcached", "rabbitmq"}
	priorityNames = []string{"app", "web", "frontend", "server", "main", "api", "ui", "http"}
)

// parsePortString parses standard Compose port strings: "8080:80", "127.0.0.1:8080:80", "8080:80/tcp", or "80"
func parsePortString(val string) (int, int) {
	clean := strings.TrimSpace(val)
	if idx := strings.Index(clean, "/"); idx != -1 {
		clean = clean[:idx]
	}
	parts := strings.Split(clean, ":")
	var hp, cp int
	switch len(parts) {
	case 1:
		cp, _ = strconv.Atoi(parts[0])
		hp = cp
	case 2:
		hp, _ = strconv.Atoi(parts[0])
		cp, _ = strconv.Atoi(parts[1])
	case 3:
		hp, _ = strconv.Atoi(parts[1])
		cp, _ = strconv.Atoi(parts[2])
	}

	if hp < 1 || hp > 65535 {
		hp = 0
	}
	if cp < 1 || cp > 65535 {
		cp = 0
	}
	return hp, cp
}

// ComposeServiceSpec captures service attributes typed strictly from YAML AST
type ComposeServiceSpec struct {
	Image    string     `yaml:"image"`
	Ports    []PortSpec `yaml:"ports"`
	Profiles []string   `yaml:"profiles"`
}

// ComposeYAML represents the top-level structure of a docker-compose file
type ComposeYAML struct {
	Version  string                        `yaml:"version"`
	Services map[string]ComposeServiceSpec `yaml:"services"`
}

// ComposeInspectionResult holds parsed details from a compose file
type ComposeInspectionResult struct {
	PrimaryService string
	DetectedPort   int
	Profiles       []string
	Services       []string
}

// isDatabaseService checks if a service name or image represents a database/cache service
func isDatabaseService(name, image string) bool {
	lowerName := strings.ToLower(name)
	lowerImg := strings.ToLower(image)
	for _, kw := range dbKeywords {
		if strings.Contains(lowerName, kw) || strings.Contains(lowerImg, kw) {
			return true
		}
	}
	return false
}

// InspectCompose parses compose YAML into a strict AST model and determines primary service, port, and profiles
func InspectCompose(content string) ComposeInspectionResult {
	result := ComposeInspectionResult{
		PrimaryService: "app",
		DetectedPort:   80,
		Profiles:       []string{},
		Services:       []string{},
	}

	var data ComposeYAML
	if err := yaml.Unmarshal([]byte(content), &data); err != nil || len(data.Services) == 0 {
		return result
	}

	// Sort service names so primary service/port detection is deterministic
	serviceNames := make([]string, 0, len(data.Services))
	for name := range data.Services {
		serviceNames = append(serviceNames, name)
	}
	sort.Strings(serviceNames)

	profileSet := make(map[string]bool)
	var webCandidateName string
	var webCandidatePort int
	var fallbackPort int

	for _, sName := range serviceNames {
		sSpec := data.Services[sName]
		// 1. Collect typed profiles
		for _, prof := range sSpec.Profiles {
			trimmed := strings.TrimSpace(prof)
			if trimmed != "" {
				profileSet[trimmed] = true
			}
		}

		// 2. Parse typed ports
		var firstServiceHostPort int
		for _, portSpec := range sSpec.Ports {
			if portSpec.HostPort > 0 && firstServiceHostPort == 0 {
				firstServiceHostPort = portSpec.HostPort
			}
		}

		if firstServiceHostPort > 0 && fallbackPort == 0 {
			fallbackPort = firstServiceHostPort
		}

		// 3. Match web candidate service
		isDB := isDatabaseService(sName, sSpec.Image)
		isPriority := false
		for _, p := range priorityNames {
			if strings.EqualFold(sName, p) {
				isPriority = true
				break
			}
		}

		if (isPriority || !isDB) && firstServiceHostPort > 0 {
			if webCandidatePort == 0 || isPriority {
				webCandidateName = sName
				webCandidatePort = firstServiceHostPort
			}
		} else if isPriority && webCandidateName == "" {
			webCandidateName = sName
		}
	}

	if webCandidateName != "" {
		result.PrimaryService = webCandidateName
	} else if len(serviceNames) > 0 {
		result.PrimaryService = serviceNames[0]
	}

	if webCandidatePort > 0 {
		result.DetectedPort = webCandidatePort
	} else if fallbackPort > 0 {
		result.DetectedPort = fallbackPort
	}

	for p := range profileSet {
		result.Profiles = append(result.Profiles, p)
	}
	result.Services = serviceNames

	return result
}
