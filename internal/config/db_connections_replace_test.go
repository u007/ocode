package config

import "testing"

// TestSameDBConnectionsComparesTunnelByValue: two loads of the same saved set
// carry distinct Tunnel pointers. The optimistic save check must still see them
// as the same set, or every save of a tunnel connection is refused as changed.
func TestSameDBConnectionsComparesTunnelByValue(t *testing.T) {
	tunnel := func() *DBTunnel {
		return &DBTunnel{Host: "bastion", RemoteHost: "db.internal", RemotePort: 5432, AuthMethod: "key"}
	}
	a := []DBConnection{{Name: "prod", Driver: DBDriverPostgres, EncryptedURL: "env", Tunnel: tunnel()}}
	b := []DBConnection{{Name: "prod", Driver: DBDriverPostgres, EncryptedURL: "env", Tunnel: tunnel()}}
	if !sameDBConnections(a, b) {
		t.Fatal("identical tunnel connections with distinct pointers compare as changed")
	}

	b[0].Tunnel.Port = 2222
	if sameDBConnections(a, b) {
		t.Fatal("a changed tunnel field compares as the same")
	}

	c := []DBConnection{{Name: "prod", Driver: DBDriverPostgres, EncryptedURL: "env"}}
	if sameDBConnections(a, c) {
		t.Fatal("a tunnel present on one side only compares as the same")
	}
}
