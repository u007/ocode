//go:build !mobile_assets

package mobile

// embeddedServerJar is empty in default builds. ServerJar reports
// ErrServerJarUnavailable with the prepare/build hint; a plain `go build ./...`
// needs no jar copy. Keep this declaration the exact opposite of
// serverjar_embed.go.
var embeddedServerJar []byte
