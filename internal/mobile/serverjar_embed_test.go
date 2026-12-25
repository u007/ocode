//go:build mobile_assets

package mobile

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

func TestServerJarEmbeddedMatchesPinnedSHA(t *testing.T) {
	jar, err := ServerJar()
	if err != nil {
		t.Fatalf("ServerJar() with mobile_assets: %v", err)
	}
	if len(jar) == 0 {
		t.Fatal("embedded server jar is empty")
	}
	sum := sha256.Sum256(jar)
	if got := hex.EncodeToString(sum[:]); got != ServerJarSHA256 {
		t.Fatalf("embedded jar sha256 = %s, want %s", got, ServerJarSHA256)
	}
}
