package outside

import (
	"encoding/base64"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
)

// tunnelToken is what cloudflared needs to run a tunnel.
type tunnelToken struct {
	Text string `json:"text"`
	// ID is the tunnel's name at Cloudflare. It isn't a secret.
	ID string `json:"id"`
}

var (
	tokenPattern    = regexp.MustCompile(`eyJ[A-Za-z0-9+/_=-]{40,}`)
	tunnelIDPattern = regexp.MustCompile(`(?i)^[0-9a-f-]{36}$`)
	plainBase64     = strings.NewReplacer("-", "+", "_", "/", "=", "")
)

// findToken returns nil when there is none. Cloudflare only shows the token inside a command,
// so the whole command may be pasted.
func findToken(pasted string) *tunnelToken {
	candidates := tokenPattern.FindAllString(pasted, -1)
	slices.SortStableFunc(candidates, func(a, b string) int { return len(b) - len(a) })
	for _, candidate := range candidates {
		if id := tunnelID(candidate); id != "" {
			return &tunnelToken{Text: candidate, ID: id}
		}
	}
	return nil
}

// tunnelID returns nothing when the text isn't a tunnel's token.
func tunnelID(text string) string {
	decoded, err := base64.RawStdEncoding.DecodeString(plainBase64.Replace(text))
	if err != nil {
		return ""
	}
	var content struct {
		Account string `json:"a"`
		Tunnel  string `json:"t"`
		Secret  string `json:"s"`
	}
	if err := json.Unmarshal(decoded, &content); err != nil {
		return ""
	}
	if content.Account == "" || content.Secret == "" || !tunnelIDPattern.MatchString(content.Tunnel) {
		return ""
	}
	return content.Tunnel
}
