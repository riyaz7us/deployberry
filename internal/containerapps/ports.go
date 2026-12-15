package containerapps

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Docker's published ports bypass the host's firewall. An app with a domain is reached through Caddy,
// which proxies to 127.0.0.1, so its HOST_PORT listens there only. An app without a domain is reached
// on HOST_PORT itself, on every interface. Templates publish "{HOST_PORT}:<port>"; the panel adds or
// removes the address when it writes the compose file.

const localhost = "127.0.0.1"

// portEntry is one published port of a compose service, in short ("[ip:]host:container[/proto]")
// or long syntax (published, host_ip).
type portEntry struct {
	node *yaml.Node
}

// hostPort returns the entry's published port and address.
func (p portEntry) hostPort() (ip, port string, ok bool) {
	switch p.node.Kind {
	case yaml.ScalarNode:
		spec, _, _ := strings.Cut(p.node.Value, "/")
		parts := strings.Split(spec, ":")
		switch len(parts) {
		case 2:
			return "", parts[0], true
		case 3:
			return parts[0], parts[1], true
		}
	case yaml.MappingNode:
		for i := 0; i+1 < len(p.node.Content); i += 2 {
			switch p.node.Content[i].Value {
			case "published":
				port = p.node.Content[i+1].Value
			case "host_ip":
				ip = p.node.Content[i+1].Value
			}
		}
		return ip, port, port != ""
	}
	return "", "", false
}

// setIP changes the entry's address; "" publishes on every interface.
func (p portEntry) setIP(ip string) {
	if p.node.Kind == yaml.ScalarNode {
		parts := strings.SplitN(p.node.Value, ":", 3)
		if len(parts) == 3 {
			parts = parts[1:]
		}
		if ip != "" {
			parts = append([]string{ip}, parts...)
		}
		p.node.Value = strings.Join(parts, ":")
		return
	}
	for i := 0; i+1 < len(p.node.Content); i += 2 {
		if p.node.Content[i].Value == "host_ip" {
			if ip == "" {
				p.node.Content = append(p.node.Content[:i], p.node.Content[i+2:]...)
			} else {
				p.node.Content[i+1].Value = ip
			}
			return
		}
	}
	if ip != "" {
		p.node.Content = append(p.node.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Value: "host_ip"},
			&yaml.Node{Kind: yaml.ScalarNode, Value: ip})
	}
}

// publishedPorts returns the published ports of every service in a compose file.
func publishedPorts(root *yaml.Node) []portEntry {
	var entries []portEntry
	if root.Kind == yaml.DocumentNode && len(root.Content) > 0 {
		root = root.Content[0]
	}
	services := mappingValue(root, "services")
	if services == nil || services.Kind != yaml.MappingNode {
		return nil
	}
	for i := 1; i < len(services.Content); i += 2 {
		ports := mappingValue(services.Content[i], "ports")
		if ports == nil || ports.Kind != yaml.SequenceNode {
			continue
		}
		for _, node := range ports.Content {
			entries = append(entries, portEntry{node})
		}
	}
	return entries
}

func mappingValue(node *yaml.Node, key string) *yaml.Node {
	if node == nil || node.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			return node.Content[i+1]
		}
	}
	return nil
}

// bindPorts makes the entries that publish hostPort listen on 127.0.0.1 (local) or on every interface.
// Other addresses that a template chose stay, except 0.0.0.0, which becomes 127.0.0.1 when local. A
// compose file that cannot be parsed is returned as it is.
func bindPorts(compose, hostPort string, local bool) string {
	var root yaml.Node
	if hostPort == "" || yaml.Unmarshal([]byte(compose), &root) != nil {
		return compose
	}
	changed := false
	for _, entry := range publishedPorts(&root) {
		ip, port, ok := entry.hostPort()
		if !ok || port != hostPort {
			continue
		}
		switch {
		case local && (ip == "" || ip == "0.0.0.0"):
			entry.setIP(localhost)
		case !local && ip == localhost:
			entry.setIP("")
		default:
			continue
		}
		changed = true
	}
	if !changed {
		return compose
	}
	var out bytes.Buffer
	encoder := yaml.NewEncoder(&out)
	encoder.SetIndent(2)
	if encoder.Encode(&root) != nil || encoder.Close() != nil {
		return compose
	}
	return out.String()
}

// publicPort reports whether the app's compose file publishes its HOST_PORT on every interface.
func publicPort(appPath string, hostPort int) bool {
	data, err := os.ReadFile(filepath.Join(appPath, "docker-compose.yml"))
	var root yaml.Node
	if err != nil || yaml.Unmarshal(data, &root) != nil {
		return false
	}
	for _, entry := range publishedPorts(&root) {
		if ip, port, ok := entry.hostPort(); ok && port == strconv.Itoa(hostPort) && ip != localhost {
			return true
		}
	}
	return false
}
