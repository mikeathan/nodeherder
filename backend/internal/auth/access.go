package auth

import (
	"fmt"
	"net/http"
	"net/netip"
	"os"
	"strings"

	"node-herder/utils"
)

// ContextAccessMode selects who may read the device-context and MCP routes without a session.
type ContextAccessMode string

const (
	// ContextAccessLocal admits loopback/private-network clients (and MCP_ALLOWED_CIDRS) without a
	// token; any other client needs a valid session or service bearer token. This is the default.
	ContextAccessLocal ContextAccessMode = "local"
	// ContextAccessToken requires a valid session or service bearer token from every client.
	ContextAccessToken ContextAccessMode = "token"
	// ContextAccessPublic admits every client, the behaviour before spec 075.
	ContextAccessPublic ContextAccessMode = "public"
)

// ContextAccessPolicy is the resolved access rule for the context/MCP routes. Allowed holds
// extra client ranges treated as local in ContextAccessLocal mode (for example a VPN range).
type ContextAccessPolicy struct {
	Mode    ContextAccessMode
	Allowed []netip.Prefix
}

// ContextAccessPolicyFromEnv reads MCP_ACCESS (local|token|public, default local) and
// MCP_ALLOWED_CIDRS. Invalid values never widen access: an unknown mode becomes local and an
// invalid range list is ignored; each problem is returned as a warning for the startup log.
func ContextAccessPolicyFromEnv() (ContextAccessPolicy, []string) {
	var warnings []string
	policy := ContextAccessPolicy{Mode: ContextAccessLocal}
	switch mode := ContextAccessMode(strings.ToLower(strings.TrimSpace(os.Getenv("MCP_ACCESS")))); mode {
	case "":
	case ContextAccessLocal, ContextAccessToken, ContextAccessPublic:
		policy.Mode = mode
	default:
		warnings = append(warnings, fmt.Sprintf("MCP_ACCESS=%q is not local, token or public; using local", mode))
	}
	allowed, err := utils.ParsePrefixList(os.Getenv("MCP_ALLOWED_CIDRS"))
	if err != nil {
		warnings = append(warnings, "MCP_ALLOWED_CIDRS is invalid and is ignored; only loopback and private-network clients pass without a token")
	} else {
		policy.Allowed = allowed
	}
	return policy, warnings
}

// admitsAnonymous reports whether a request without a valid token may pass the policy.
func (p ContextAccessPolicy) admitsAnonymous(r *http.Request) bool {
	switch p.Mode {
	case ContextAccessPublic:
		return true
	case ContextAccessToken:
		return false
	}
	client, ok := utils.ResolveClientIP(r)
	return ok && (utils.IsLocalAddr(client) || utils.PrefixesContain(p.Allowed, client))
}

// ContextAccess gates the device-context and MCP routes. A valid, unrevoked session cookie or
// bearer token always passes and attaches the caller's identity (so MCP SSE sessions stay bound
// to one principal). Without one, the policy decides. An invalid or expired token from a client
// the policy admits anonymously is ignored rather than rejected, so long-running LAN clients with
// a stale token keep working; elsewhere the request receives 401.
func (m *Provider) ContextAccess(policy ContextAccessPolicy) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if token := requestToken(r); token != "" && !m.blacklist.IsBlacklisted(token) {
				if user, err := m.jwt.ValidateJWT(token); err == nil {
					next.ServeHTTP(w, withSession(r, token, user, m.blacklist))
					return
				}
			}
			if policy.admitsAnonymous(r) {
				next.ServeHTTP(w, r)
				return
			}
			w.Header().Set("WWW-Authenticate", `Bearer realm="nodeherder"`)
			writeJSONAuthError(w, http.StatusUnauthorized, "authentication required")
		})
	}
}
