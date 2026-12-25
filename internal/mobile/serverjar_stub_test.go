//go:build !mobile_assets

package mobile

import (
	"errors"
	"strings"
	"testing"
)

func TestServerJarStubReportsPrepareHint(t *testing.T) {
	jar, err := ServerJar()
	if err == nil {
		t.Fatal("ServerJar() succeeded in a build without mobile_assets")
	}
	if jar != nil {
		t.Fatalf("ServerJar() returned %d bytes alongside error", len(jar))
	}
	if !errors.Is(err, ErrServerJarUnavailable) {
		t.Fatalf("error %v does not wrap ErrServerJarUnavailable", err)
	}
	msg := err.Error()
	for _, want := range []string{"make prepare-mobile-assets", "-tags mobile_assets"} {
		if !strings.Contains(msg, want) {
			t.Errorf("stub error %q missing %q", msg, want)
		}
	}
	if len(embeddedServerJar) != 0 {
		t.Fatalf("embeddedServerJar has %d bytes in stub build", len(embeddedServerJar))
	}
}

func TestServerJarPinnedConstants(t *testing.T) {
	if ServerVersion != "5.2" {
		t.Fatalf("ServerVersion = %q, want 5.2", ServerVersion)
	}
	if ServerJarAssetName != "scrcpy-server-v5.2.jar" {
		t.Fatalf("ServerJarAssetName = %q", ServerJarAssetName)
	}
	if len(ServerJarSHA256) != 64 {
		t.Fatalf("ServerJarSHA256 length = %d, want 64", len(ServerJarSHA256))
	}
	for _, r := range ServerJarSHA256 {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f')) {
			t.Fatalf("ServerJarSHA256 contains non-lowercase-hex %q", r)
		}
	}
}
