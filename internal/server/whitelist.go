package server

import (
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"

	"github.com/riyaz7us/deployberry/internal/shared/repository"

	"github.com/golang-jwt/jwt/v5"
	"gorm.io/gorm"
)

// agentRole marks the token that `deployberry register-agent` issues for an orchestrator.
const agentRole = "agent"

// The whitelist limits the orchestrator's token only: when register-agent was given a whitelist_ip,
// requests with that token must come from one of its addresses (separated by commas or spaces).
// Tokens from POST /api/login, the login itself and public routes such as backup downloads are not
// limited, so that the panel's own users can still sign in from anywhere.

// revoked reports whether an orchestrator token is older than the last one that register-agent
// issued, or was cancelled by revoke-agent.
func revoked(issuedAt *jwt.NumericDate) (bool, error) {
	var config repository.Config
	err := repository.GetDB().Where("key = ?", repository.AgentTokensSinceKey).First(&config).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	since, err := strconv.ParseInt(config.Value, 10, 64)
	if err != nil {
		return false, err
	}
	return issuedAt == nil || issuedAt.Unix() < since, nil
}

// whitelist returns the whitelisted addresses, or none when register-agent set no whitelist_ip.
func whitelist() ([]string, error) {
	var config repository.Config
	err := repository.GetDB().Where("key = ?", "whitelist_ip").First(&config).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return strings.FieldsFunc(config.Value, func(r rune) bool { return r == ',' || r == ' ' }), nil
}

// clientIP is the address a request came from. X-Forwarded-For is believed only from a proxy on
// this server (a loopback peer), and only its last address, the one that proxy added.
func clientIP(r *http.Request) net.IP {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return ip
	}
	forwarded := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	if last := net.ParseIP(strings.TrimSpace(forwarded[len(forwarded)-1])); last != nil {
		return last
	}
	return ip
}

// allowed reports whether ip is one of the whitelisted addresses; with none, every address is.
func allowed(ip net.IP, addresses []string) bool {
	if len(addresses) == 0 {
		return true
	}
	for _, address := range addresses {
		if ip != nil && ip.Equal(net.ParseIP(address)) {
			return true
		}
	}
	return false
}
