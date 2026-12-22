package firewall

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"

	"github.com/riyaz7us/deployberry/internal/shared/errs"
)

// RuleDirection represents inbound or outbound rule traffic direction
type RuleDirection string

// RuleAction represents allow (accept) or deny (block) action
type RuleAction string

// Protocol represents transport protocol (tcp, udp, any)
type Protocol string

const (
	DirectionIn  RuleDirection = "in"
	DirectionOut RuleDirection = "out"

	ActionAllow RuleAction = "allow"
	ActionDeny  RuleAction = "deny"

	ProtoTCP Protocol = "tcp"
	ProtoUDP Protocol = "udp"
	ProtoAny Protocol = "any"
)

// Package-level precompiled regex for UFW status parsing
var reUFWRule = regexp.MustCompile(`^\[\s*(\d+)\]\s+(.+?)\s+(ALLOW|DENY|REJECT)\s+(IN|OUT)?\s*(.*)$`)

// Rule defines a firewall filtering rule
type Rule struct {
	ID          string        `json:"id,omitempty"`          // Rule identifier / number / handle
	Port        string        `json:"port"`                  // Port number, range (e.g., "80", "443", "8000:8080"), or "any"
	Protocol    Protocol      `json:"protocol"`              // tcp, udp, any
	Direction   RuleDirection `json:"direction"`             // in, out
	Action      RuleAction    `json:"action"`                // allow, deny
	Source      string        `json:"source,omitempty"`      // IP CIDR or "any"
	Destination string        `json:"destination,omitempty"` // IP CIDR or "any"
	Comment     string        `json:"comment,omitempty"`     // Description / label
}

// FirewallStatus represents the operational status of the active engine
type FirewallStatus struct {
	Active     bool   `json:"active"`
	Engine     string `json:"engine"` // "ufw", "firewalld", "nftables"
	RulesCount int    `json:"rules_count"`
}

// Driver defines the interface for underlying OS firewall engines
type Driver interface {
	Name() string
	GetStatus() (FirewallStatus, error)
	Enable() error
	Disable() error
	ListRules() ([]Rule, error)
	AddRule(rule Rule) error
	DeleteRule(rule Rule) error
}

// -----------------------------------------------------------------------------
// Driver Detection
// -----------------------------------------------------------------------------

// GetDriver auto-detects and returns the best active system firewall driver
func GetDriver() Driver {
	// 1. Check UFW (Ubuntu / Debian standard)
	if isCommandAvailable("ufw") {
		ufw := &UFWDriver{}
		status, err := ufw.GetStatus()
		if err == nil && status.Active {
			return ufw
		}
	}

	// 2. Check Firewalld (Fedora / RHEL / CentOS standard)
	if isCommandAvailable("firewall-cmd") {
		fwd := &FirewalldDriver{}
		status, err := fwd.GetStatus()
		if err == nil && status.Active {
			return fwd
		}
	}

	// 3. Fallback to native UFW driver if installed (even if inactive, so we can enable it)
	if isCommandAvailable("ufw") {
		return &UFWDriver{}
	}

	// 4. Default to Nftables driver (universal modern Linux kernel backend)
	return &NftablesDriver{}
}

func isCommandAvailable(cmd string) bool {
	_, err := exec.LookPath(cmd)
	return err == nil
}

// run is runCmd, replaced in tests
var run = runCmd

func runCmd(cmd string, args ...string) (string, error) {
	c := exec.Command(cmd, args...)
	var out bytes.Buffer
	var stderr bytes.Buffer
	c.Stdout = &out
	c.Stderr = &stderr
	err := c.Run()
	if err != nil {
		// The firewall tool's own message, such as ufw's "ERROR: Bad port", says what is wrong
		if message := strings.TrimSpace(stderr.String()); message != "" {
			return "", errs.Wrap(err, message)
		}
		return "", errs.Wrapf(err, "Failed to run %s %s", cmd, strings.Join(args, " "))
	}
	return strings.TrimSpace(out.String()), nil
}

// -----------------------------------------------------------------------------
// 1. UFW Driver Implementation (Ubuntu / Debian)
// -----------------------------------------------------------------------------

type UFWDriver struct{}

func (d *UFWDriver) Name() string { return "ufw" }

func (d *UFWDriver) GetStatus() (FirewallStatus, error) {
	out, err := runCmd("ufw", "status")
	if err != nil {
		return FirewallStatus{Active: false, Engine: "ufw"}, nil
	}

	isActive := strings.Contains(strings.ToLower(out), "status: active")
	rules, _ := d.ListRules()

	return FirewallStatus{
		Active:     isActive,
		Engine:     "ufw",
		RulesCount: len(rules),
	}, nil
}

// Enable turns ufw on without cutting anything off: what keeps the server, its containers and its
// pods working is allowed first, and if any of that fails the firewall stays off.
func (d *UFWDriver) Enable() error {
	var commands [][]string
	allow := func(port, comment string) {
		commands = append(commands, []string{"allow", port, "comment", comment})
	}
	for _, port := range sshPorts() {
		allow(port+"/tcp", "SSH")
	}
	allow("80/tcp", "Web")
	allow("443/tcp", "Web")
	allow("443/udp", "Web")
	allow(agentPort+"/tcp", "DeployBerry")
	for _, network := range containerNetworks {
		commands = append(commands, []string{"allow", "from", network, "comment", "Containers and pods"})
	}
	// ufw drops forwarded traffic by default, which would cut pods off from each other and the internet
	commands = append(commands, []string{"default", "allow", "routed"}, []string{"--force", "enable"})

	for _, args := range commands {
		if _, err := run("ufw", args...); err != nil {
			return err
		}
	}
	return nil
}

func (d *UFWDriver) Disable() error {
	_, err := runCmd("ufw", "disable")
	return err
}

func (d *UFWDriver) ListRules() ([]Rule, error) {
	out, err := run("ufw", "status", "numbered")
	if err != nil {
		return nil, err
	}

	var rules []Rule
	lines := strings.Split(out, "\n")

	for _, line := range lines {
		line = strings.TrimSpace(line)
		comment := ""
		if at := strings.Index(line, " # "); at >= 0 {
			line, comment = strings.TrimSpace(line[:at]), strings.TrimSpace(line[at+3:])
		}
		matches := reUFWRule.FindStringSubmatch(strings.ReplaceAll(line, " (v6)", ""))
		if len(matches) >= 5 {
			numStr := matches[1]
			portProto := strings.TrimSpace(matches[2])
			actionStr := strings.ToLower(matches[3])
			dirStr := strings.ToLower(matches[4])
			sourceDest := strings.TrimSpace(matches[5])

			// Strip trailing notes like "(v6)"
			sourceDest = strings.TrimSuffix(sourceDest, "(v6)")
			sourceDest = strings.TrimSpace(sourceDest)

			// Parse port and protocol
			port := portProto
			proto := ProtoAny
			if strings.Contains(portProto, "/") {
				parts := strings.Split(portProto, "/")
				port = parts[0]
				proto = Protocol(strings.ToLower(parts[1]))
			}

			direction := DirectionIn
			if dirStr == "out" {
				direction = DirectionOut
			}

			action := ActionAllow
			if actionStr == "deny" || actionStr == "reject" {
				action = ActionDeny
			}

			rules = append(rules, Rule{
				ID:        numStr,
				Port:      port,
				Protocol:  proto,
				Direction: direction,
				Action:    action,
				Source:    sourceDest,
				Comment:   comment,
			})
		}
	}

	return rules, nil
}

func (d *UFWDriver) AddRule(rule Rule) error {
	args := []string{}

	if rule.Action == ActionDeny {
		args = append(args, "deny")
	} else {
		args = append(args, "allow")
	}

	if rule.Direction == DirectionOut {
		args = append(args, "out")
	} else {
		args = append(args, "in")
	}

	portSpec := rule.Port
	if rule.Protocol == ProtoTCP || rule.Protocol == ProtoUDP {
		portSpec = fmt.Sprintf("%s/%s", rule.Port, rule.Protocol)
	}

	if rule.Source != "" && rule.Source != "any" && rule.Source != "Anywhere" {
		args = append(args, "from", rule.Source, "to", "any", "port", rule.Port)
		if rule.Protocol == ProtoTCP || rule.Protocol == ProtoUDP {
			args = append(args, "proto", string(rule.Protocol))
		}
	} else {
		args = append(args, portSpec)
	}

	if rule.Comment != "" {
		args = append(args, "comment", rule.Comment)
	}

	_, err := runCmd("ufw", args...)
	return err
}

func (d *UFWDriver) DeleteRule(rule Rule) error {
	if rule.ID != "" {
		_, err := runCmd("ufw", "--force", "delete", rule.ID)
		return err
	}

	args := []string{"delete"}
	if rule.Action == ActionDeny {
		args = append(args, "deny")
	} else {
		args = append(args, "allow")
	}

	if rule.Direction == DirectionOut {
		args = append(args, "out")
	}

	portSpec := rule.Port
	if rule.Protocol == ProtoTCP || rule.Protocol == ProtoUDP {
		portSpec = fmt.Sprintf("%s/%s", rule.Port, rule.Protocol)
	}
	args = append(args, portSpec)

	_, err := runCmd("ufw", args...)
	return err
}

// -----------------------------------------------------------------------------
// 2. Firewalld Driver Implementation (Fedora / RHEL / CentOS)
// -----------------------------------------------------------------------------

type FirewalldDriver struct{}

func (d *FirewalldDriver) Name() string { return "firewalld" }

func (d *FirewalldDriver) GetStatus() (FirewallStatus, error) {
	out, err := runCmd("firewall-cmd", "--state")
	isActive := err == nil && strings.TrimSpace(out) == "running"
	rules, _ := d.ListRules()

	return FirewallStatus{
		Active:     isActive,
		Engine:     "firewalld",
		RulesCount: len(rules),
	}, nil
}

func (d *FirewalldDriver) Enable() error {
	_, err := runCmd("systemctl", "start", "firewalld")
	return err
}

func (d *FirewalldDriver) Disable() error {
	_, err := runCmd("systemctl", "stop", "firewalld")
	return err
}

func (d *FirewalldDriver) ListRules() ([]Rule, error) {
	out, err := runCmd("firewall-cmd", "--list-ports")
	if err != nil {
		return nil, err
	}

	var rules []Rule
	fields := strings.Fields(out)
	for i, f := range fields {
		parts := strings.Split(f, "/")
		if len(parts) == 2 {
			rules = append(rules, Rule{
				ID:        strconv.Itoa(i + 1),
				Port:      parts[0],
				Protocol:  Protocol(parts[1]),
				Direction: DirectionIn,
				Action:    ActionAllow,
			})
		}
	}

	return rules, nil
}

func (d *FirewalldDriver) AddRule(rule Rule) error {
	proto := string(rule.Protocol)
	if proto == "" || proto == "any" {
		proto = "tcp"
	}
	portArg := fmt.Sprintf("--add-port=%s/%s", rule.Port, proto)

	_, err := runCmd("firewall-cmd", "--permanent", portArg)
	if err != nil {
		return err
	}
	_, err = runCmd("firewall-cmd", "--reload")
	return err
}

func (d *FirewalldDriver) DeleteRule(rule Rule) error {
	proto := string(rule.Protocol)
	if proto == "" || proto == "any" {
		proto = "tcp"
	}
	portArg := fmt.Sprintf("--remove-port=%s/%s", rule.Port, proto)

	_, err := runCmd("firewall-cmd", "--permanent", portArg)
	if err != nil {
		return err
	}
	_, err = runCmd("firewall-cmd", "--reload")
	return err
}

// -----------------------------------------------------------------------------
// 3. Nftables Driver Implementation (Universal Linux Backend)
// -----------------------------------------------------------------------------

type NftablesDriver struct{}

func (d *NftablesDriver) Name() string { return "nftables" }

func (d *NftablesDriver) GetStatus() (FirewallStatus, error) {
	_, err := runCmd("nft", "list", "ruleset")
	isActive := err == nil
	rules, _ := d.ListRules()

	return FirewallStatus{
		Active:     isActive,
		Engine:     "nftables",
		RulesCount: len(rules),
	}, nil
}

// The rules live in a table of their own, so that Docker's and Kubernetes' rules are never touched
const nftTable = "deployberry"

func (d *NftablesDriver) Enable() error {
	if _, err := run("nft", "add", "table", "inet", nftTable); err != nil {
		return err
	}
	for _, chain := range []string{"input", "output"} {
		if _, err := run("nft", "add", "chain", "inet", nftTable, chain,
			"{ type filter hook "+chain+" priority 0; policy accept; }"); err != nil {
			return err
		}
	}
	return nil
}

func (d *NftablesDriver) Disable() error {
	if _, err := run("nft", "list", "table", "inet", nftTable); err != nil {
		return nil // never enabled
	}
	_, err := run("nft", "delete", "table", "inet", nftTable)
	return err
}

type nftJSONOutput struct {
	Nftables []map[string]interface{} `json:"nftables"`
}

func (d *NftablesDriver) ListRules() ([]Rule, error) {
	out, err := runCmd("nft", "-j", "list", "ruleset")
	if err != nil {
		return nil, err
	}

	var parsed nftJSONOutput
	if err := json.Unmarshal([]byte(out), &parsed); err != nil {
		return nil, errs.Wrap(err, "Failed to read the nftables ruleset")
	}

	var rules []Rule
	for _, item := range parsed.Nftables {
		if ruleObj, ok := item["rule"].(map[string]interface{}); ok && ruleObj["table"] == nftTable {
			handleVal, _ := ruleObj["handle"].(float64)
			chainVal, _ := ruleObj["chain"].(string)
			commentVal, _ := ruleObj["comment"].(string)

			dir := DirectionIn
			if strings.Contains(chainVal, "output") {
				dir = DirectionOut
			}

			port := "any"
			proto := ProtoAny

			// Parse expressions array if present
			if exprs, ok := ruleObj["expr"].([]interface{}); ok {
				for _, e := range exprs {
					if exprMap, ok := e.(map[string]interface{}); ok {
						if matchMap, ok := exprMap["match"].(map[string]interface{}); ok {
							if rightVal, ok := matchMap["right"].(float64); ok {
								port = fmt.Sprintf("%.0f", rightVal)
							}
						}
					}
				}
			}

			handleStr := fmt.Sprintf("%.0f", handleVal)
			rules = append(rules, Rule{
				ID:        handleStr,
				Port:      port,
				Protocol:  proto,
				Direction: dir,
				Action:    ActionAllow,
				Comment:   commentVal,
			})
		}
	}

	return rules, nil
}

func (d *NftablesDriver) AddRule(rule Rule) error {
	_ = d.Enable()

	chain := "input"
	if rule.Direction == DirectionOut {
		chain = "output"
	}

	action := "accept"
	if rule.Action == ActionDeny {
		action = "drop"
	}

	proto := string(rule.Protocol)
	if proto == "" || proto == "any" {
		proto = "tcp"
	}

	args := []string{"add", "rule", "inet", nftTable, chain, proto, "dport", rule.Port, action}
	if rule.Comment != "" {
		args = append(args, "comment", rule.Comment)
	}

	_, err := runCmd("nft", args...)
	return err
}

func (d *NftablesDriver) DeleteRule(rule Rule) error {
	if rule.ID == "" {
		return errs.New("Rule handle ID required for nftables deletion")
	}

	chain := "input"
	if rule.Direction == DirectionOut {
		chain = "output"
	}

	_, err := run("nft", "delete", "rule", "inet", nftTable, chain, "handle", rule.ID)
	return err
}

// -----------------------------------------------------------------------------
// Protection against locking yourself out
// -----------------------------------------------------------------------------

// agentPort is where DeployBerry itself is served
const agentPort = "7717"

// containerNetworks are Docker's default address pool and k3s' pod and service networks
var containerNetworks = []string{"172.16.0.0/12", "10.42.0.0/16", "10.43.0.0/16"}

// ErrProtected is returned for a change that would cut off access to the server
var ErrProtected = errors.New("Not allowed")

// sshPorts are the ports sshd listens on, or 22 if it cannot be asked
func sshPorts() []string {
	var ports []string
	out, _ := run("sshd", "-T")
	for _, line := range strings.Split(out, "\n") {
		if fields := strings.Fields(line); len(fields) == 2 && fields[0] == "port" {
			ports = append(ports, fields[1])
		}
	}
	if len(ports) == 0 {
		return []string{"22"}
	}
	return ports
}

func anySource(source string) bool {
	return source == "" || source == "any" || source == "Anywhere" || source == "0.0.0.0/0"
}

// protectedPort returns the SSH or DeployBerry port that spec ("22", "20:30", "any") covers, if any
func protectedPort(spec string) string {
	low, high, isRange := strings.Cut(spec, ":")
	if !isRange {
		high = low
	}
	from, errFrom := strconv.Atoi(low)
	to, errTo := strconv.Atoi(high)
	for _, port := range append(sshPorts(), agentPort) {
		number, _ := strconv.Atoi(port)
		if spec == "any" || (errFrom == nil && errTo == nil && number >= from && number <= to) {
			return port
		}
	}
	return ""
}

// -----------------------------------------------------------------------------
// Top-Level Public Package Helper API Functions
// -----------------------------------------------------------------------------

// failed names the operation in front of err. Unlike errs.Wrap it keeps the firewall tool's message
// in the message for the user.
func failed(err error, operation string) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %w", operation, err)
}

func GetStatus() (FirewallStatus, error) {
	status, err := GetDriver().GetStatus()
	return status, failed(err, "Failed to read the firewall status")
}

// Enable activates the system firewall engine and allows user-selected initial ports (e.g. 7717, 22, 80, 443)
func Enable(initialPorts ...string) error {
	driver := GetDriver()
	if err := driver.Enable(); err != nil {
		return failed(err, "Failed to enable the firewall")
	}

	portComments := map[string]string{
		"7717": "Deployberry Admin Panel",
		"22":   "SSH Access",
		"80":   "HTTP Web Traffic",
		"443":  "HTTPS Web Traffic",
	}

	for _, port := range initialPorts {
		port = strings.TrimSpace(port)
		if port == "" {
			continue
		}
		comment := portComments[port]
		if comment == "" {
			comment = "Allowed Port"
		}
		_ = driver.AddRule(Rule{
			Port:      port,
			Protocol:  ProtoTCP,
			Direction: DirectionIn,
			Action:    ActionAllow,
			Comment:   comment,
		})
	}

	return nil
}

func Disable() error {
	return failed(GetDriver().Disable(), "Failed to disable the firewall")
}

func ListRules() ([]Rule, error) {
	rules, err := GetDriver().ListRules()
	return rules, failed(err, "Failed to list the firewall rules")
}

func GetRulesByDirection(dir RuleDirection) ([]Rule, error) {
	all, err := ListRules()
	if err != nil {
		return nil, err
	}

	var filtered []Rule
	for _, r := range all {
		if r.Direction == dir {
			filtered = append(filtered, r)
		}
	}
	return filtered, nil
}

func AddRule(rule Rule) error {
	if rule.Action == ActionDeny && rule.Direction != DirectionOut && anySource(rule.Source) {
		if port := protectedPort(rule.Port); port != "" {
			return fmt.Errorf("%w: blocking port %s for everyone would lock you out", ErrProtected, port)
		}
	}
	return failed(GetDriver().AddRule(rule), "Failed to add the firewall rule")
}

func AllowPort(port string, proto Protocol, dir RuleDirection, comment string) error {
	return AddRule(Rule{
		Port:      port,
		Protocol:  proto,
		Direction: dir,
		Action:    ActionAllow,
		Comment:   comment,
	})
}

func BlockPort(port string, proto Protocol, dir RuleDirection, comment string) error {
	return AddRule(Rule{
		Port:      port,
		Protocol:  proto,
		Direction: dir,
		Action:    ActionDeny,
		Comment:   comment,
	})
}

func DeleteRule(rule Rule) error {
	if rule.ID != "" {
		rules, err := GetDriver().ListRules()
		if err != nil {
			return failed(err, "Failed to delete the firewall rule")
		}
		for _, existing := range rules {
			if existing.ID == rule.ID {
				rule = existing
			}
		}
	}
	if rule.Action != ActionDeny && rule.Direction != DirectionOut && rule.Port != "Anywhere" {
		if port := protectedPort(rule.Port); port != "" {
			return fmt.Errorf("%w: port %s is how this server is reached", ErrProtected, port)
		}
	}
	return failed(GetDriver().DeleteRule(rule), "Failed to delete the firewall rule")
}
