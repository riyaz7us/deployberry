package webservers

import (
	"fmt"
	"net"
	"strings"
	"testing"
)

// Caddy does not start while another program holds its ports, and nothing is stopped for it.
func TestPortsTaken(t *testing.T) {
	l, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	taken := fmt.Sprint(l.Addr().(*net.TCPAddr).Port)

	free, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	freePort := fmt.Sprint(free.Addr().(*net.TCPAddr).Port)
	free.Close()

	original := caddyPorts
	t.Cleanup(func() { caddyPorts = original })

	caddyPorts = []string{freePort}
	if err := portsTaken(); err != nil {
		t.Errorf("free port: %v", err)
	}
	caddyPorts = []string{freePort, taken}
	err = portsTaken()
	if !IsPortsTaken(err) || !strings.HasPrefix(err.Error(), "Port "+taken+" is used by ") || strings.Contains(err.Error(), "Port "+freePort) {
		t.Errorf("taken port: %v", err)
	}
	if _, err := net.Listen("tcp", ":"+taken); err == nil {
		t.Error("the program holding the port was stopped")
	}
}
