package containerapps

import (
	"bufio"
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The real followLogs kills docker compose with everything it started when the context ends.
func TestFollowLogsKillsProcessGroup(t *testing.T) {
	bin := t.TempDir()
	pidFile := filepath.Join(bin, "child.pid")
	// A fake docker: prints its arguments, starts a child that would outlive it, and keeps running.
	script := "#!/bin/sh\necho \"$@\"\nsleep 300 &\necho $! > " + pidFile + "\nwait\n"
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))

	ctx, cancel := context.WithCancel(context.Background())
	output, wait, err := followLogs(ctx, bin, []string{"logs", "-f"})
	if err != nil {
		t.Fatal(err)
	}
	defer output.Close()
	line, err := bufio.NewReader(output).ReadString('\n')
	if err != nil || line != "compose logs -f\n" {
		t.Fatalf("first line %q, %v", line, err)
	}
	var child int
	for deadline := time.Now().Add(5 * time.Second); child == 0; time.Sleep(10 * time.Millisecond) {
		data, _ := os.ReadFile(pidFile)
		child, _ = strconv.Atoi(strings.TrimSpace(string(data)))
		if time.Now().After(deadline) {
			t.Fatal("the fake docker did not start its child")
		}
	}

	cancel()
	done := make(chan error, 1)
	go func() { done <- wait() }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("wait did not return after cancelling")
	}
	for deadline := time.Now().Add(5 * time.Second); syscall.Kill(child, 0) == nil; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the child of docker compose survived")
		}
	}
}
