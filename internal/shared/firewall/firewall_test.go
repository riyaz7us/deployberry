package firewall

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// fake records the commands and answers them from out, by their first words
func fake(t *testing.T, out map[string]string, fail string) *[]string {
	commands := []string{}
	real := run
	run = func(cmd string, args ...string) (string, error) {
		line := strings.Join(append([]string{cmd}, args...), " ")
		commands = append(commands, line)
		if fail != "" && strings.HasPrefix(line, fail) {
			return "", errors.New("failed")
		}
		return out[line], nil
	}
	t.Cleanup(func() { run = real })
	return &commands
}

func TestEnableAllowsAccessFirst(t *testing.T) {
	commands := fake(t, map[string]string{"sshd -T": "port 2222\nx11forwarding no"}, "")
	if err := (&UFWDriver{}).Enable(); err != nil {
		t.Fatal(err)
	}
	if last := (*commands)[len(*commands)-1]; last != "ufw --force enable" {
		t.Fatalf("last command = %q", last)
	}
	for _, want := range []string{"ufw allow 2222/tcp comment SSH", "ufw allow from 10.42.0.0/16 comment Containers and pods", "ufw default allow routed"} {
		if !slices.Contains(*commands, want) {
			t.Errorf("missing %q", want)
		}
	}
}

func TestEnableStaysOffWhenARuleFails(t *testing.T) {
	commands := fake(t, nil, "ufw allow 22/tcp")
	if err := (&UFWDriver{}).Enable(); err == nil {
		t.Fatal("no error")
	}
	if slices.Contains(*commands, "ufw --force enable") {
		t.Error("enabled anyway")
	}
}

func TestAccessCannotBeBlocked(t *testing.T) {
	fake(t, nil, "")
	for _, port := range []string{"22", "20:30", "7717", "any"} {
		err := AddRule(Rule{Port: port, Action: ActionDeny, Direction: DirectionIn})
		if !errors.Is(err, ErrProtected) {
			t.Errorf("deny %s: %v", port, err)
		}
	}
	if err := DeleteRule(Rule{Port: "22", Action: ActionAllow}); !errors.Is(err, ErrProtected) {
		t.Errorf("delete the SSH rule: %v", err)
	}
}

func TestListRulesReadsCommentsAndIPv6(t *testing.T) {
	fake(t, map[string]string{"ufw status numbered": "[ 1] 22/tcp                     ALLOW IN    Anywhere                   # SSH\n[ 2] 80/tcp (v6)                ALLOW IN    Anywhere (v6)"}, "")
	rules, err := (&UFWDriver{}).ListRules()
	if err != nil || len(rules) != 2 {
		t.Fatalf("rules = %+v, %v", rules, err)
	}
	if rules[0].Comment != "SSH" || rules[0].Source != "Anywhere" || rules[1].Port != "80" || rules[1].Protocol != ProtoTCP {
		t.Errorf("rules = %+v", rules)
	}
}
