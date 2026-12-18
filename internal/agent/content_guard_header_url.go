package agent

import "strings"

// contentGuardTrimHeaderURLDelimiter removes ONLY the structural delimiter the
// host appends directly after the URL in a guarded result header: a colon after
// find/console/network/fill_form, a comma after snapshot. text and pick end the
// URL at a space, so they trim nothing. Trimming only the action's known
// delimiter keeps a real URL that ends in punctuation (for example "/app;")
// intact, so the path-prefix allowlist still fails closed on it.
func contentGuardTrimHeaderURLDelimiter(action, rawURL string) string {
	switch action {
	case "snapshot":
		return strings.TrimSuffix(rawURL, ",")
	case "find", "console", "network", "fill_form":
		return strings.TrimSuffix(rawURL, ":")
	default:
		return rawURL
	}
}
