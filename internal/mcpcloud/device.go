// Package mcpcloud runs ocode's side of the public HTTPS cloud-connector
// relay. The ocode app long-polls kakiit with its sync bearer, executes
// relayed JSON-RPC requests in-process through the cloud allowlist, and posts
// replies back. Nothing listens for inbound connections.
package mcpcloud

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/u007/ocode/internal/paths"
	"github.com/u007/ocode/internal/secretfile"
)

// Device is this ocode install's stable cloud-connector identity.
type Device struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

var deviceIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{8,64}$`)

// DeviceFilePath is where the relay device identity is stored.
func DeviceFilePath() (string, error) {
	dir, err := paths.OcodeGlobalDataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "mcp", "cloud-device.json"), nil
}

// LoadOrCreateDevice returns the stable device identity, creating it on first
// use. The id is 16 random bytes (32 URL-safe hex chars); the name defaults to
// the hostname.
func LoadOrCreateDevice() (Device, error) {
	path, err := DeviceFilePath()
	if err != nil {
		return Device{}, err
	}
	data, err := os.ReadFile(path)
	if err == nil {
		var d Device
		if err := json.Unmarshal(data, &d); err != nil {
			return Device{}, fmt.Errorf("parse %s: %w", path, err)
		}
		if !deviceIDPattern.MatchString(d.ID) || strings.TrimSpace(d.Name) == "" {
			return Device{}, fmt.Errorf("%s has an invalid device identity", path)
		}
		return d, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return Device{}, err
	}
	id, err := newDeviceID()
	if err != nil {
		return Device{}, err
	}
	d := Device{ID: id, Name: defaultDeviceName()}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return Device{}, err
	}
	out, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return Device{}, err
	}
	out = append(out, '\n')
	if err := secretfile.WriteFileAtomic(path, out, 0o600); err != nil {
		return Device{}, err
	}
	return d, nil
}

func newDeviceID() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate device id: %w", err)
	}
	return hex.EncodeToString(buf), nil
}

func defaultDeviceName() string {
	host, err := os.Hostname()
	if err != nil || strings.TrimSpace(host) == "" {
		return "ocode"
	}
	name := strings.TrimSpace(host)
	if len(name) > 64 {
		name = name[:64]
	}
	return name
}
