package mobile

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
)

const (
	// ServerVersion is the pinned scrcpy server protocol version used by the
	// mobile mirror client and server jar.
	ServerVersion = "5.2"

	// ServerJarAssetName is the embedded server jar file name.
	ServerJarAssetName = "scrcpy-server-v5.2.jar"

	// ServerJarSHA256 is the pinned SHA-256 of the upstream scrcpy-server-v5.2
	// release asset.
	ServerJarSHA256 = "24c077cb675b72adfa759e9d46a561585201a999fba172e196de85c71aae7e56"
)

// ErrServerJarUnavailable reports a build without the embedded scrcpy server
// jar (no `mobile_assets` build tag).
var ErrServerJarUnavailable = errors.New("mobile: scrcpy server jar is not embedded in this build")

// ServerJar returns the embedded scrcpy v5.2 server jar bytes after verifying
// the pinned SHA-256. Builds without `-tags mobile_assets` return
// ErrServerJarUnavailable with the prepare/build command hint.
func ServerJar() ([]byte, error) {
	if len(embeddedServerJar) == 0 {
		return nil, fmt.Errorf("%w: run `make prepare-mobile-assets` and build with `-tags mobile_assets`", ErrServerJarUnavailable)
	}
	sum := sha256.Sum256(embeddedServerJar)
	if got := hex.EncodeToString(sum[:]); got != ServerJarSHA256 {
		return nil, fmt.Errorf("mobile: embedded %s sha256 mismatch: got %s want %s", ServerJarAssetName, got, ServerJarSHA256)
	}
	return embeddedServerJar, nil
}
