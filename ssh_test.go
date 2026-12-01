package main

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

func TestParseSSHAddr(t *testing.T) {
	tests := []struct {
		name     string
		addr     string
		wantUser string
		wantHost string
	}{
		{"user and host", "ubuntu@host.example.com", "ubuntu", "host.example.com:22"},
		{"ip only", "10.0.0.1", "root", "10.0.0.1:22"},
		{"user and ip with port", "deploy@10.0.0.1:2222", "deploy", "10.0.0.1:2222"},
		{"host with port", "host.example.com:2222", "root", "host.example.com:2222"},
		{"user and ip", "admin@192.168.1.1", "admin", "192.168.1.1:22"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			user, host := parseSSHAddr(tt.addr)
			if user != tt.wantUser {
				t.Errorf("user = %q, want %q", user, tt.wantUser)
			}
			if host != tt.wantHost {
				t.Errorf("host = %q, want %q", host, tt.wantHost)
			}
		})
	}
}

func testHostKey(t *testing.T, curve elliptic.Curve) ssh.Signer {
	t.Helper()
	var key crypto.Signer
	var err error
	if curve == nil {
		_, key, err = ed25519.GenerateKey(rand.Reader)
	} else {
		key, err = ecdsa.GenerateKey(curve, rand.Reader)
	}
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromSigner(key)
	if err != nil {
		t.Fatal(err)
	}
	return signer
}

// startTestSSHServer accepts connections with the given host keys and
// returns its address.
func startTestSSHServer(t *testing.T, hostKeys ...ssh.Signer) string {
	t.Helper()
	config := &ssh.ServerConfig{NoClientAuth: true}
	for _, k := range hostKeys {
		config.AddHostKey(k)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				ssh.NewServerConn(conn, config)
			}()
		}
	}()
	return ln.Addr().String()
}

func writeKnownHosts(t *testing.T, lines ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "known_hosts")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func dialWithHostKeyCheck(knownHosts, hostport string) error {
	check, algorithms, err := hostKeyCheck(knownHosts, hostport)
	if err != nil {
		return err
	}
	client, err := ssh.Dial("tcp", hostport, &ssh.ClientConfig{
		User:              "test",
		HostKeyCallback:   check,
		HostKeyAlgorithms: algorithms,
	})
	if err != nil {
		return err
	}
	client.Close()
	return nil
}

func TestHostKeyCheck(t *testing.T) {
	ed := testHostKey(t, nil)
	ecdsaKey := testHostKey(t, elliptic.P256())
	other := testHostKey(t, nil)

	t.Run("known key connects", func(t *testing.T) {
		addr := startTestSSHServer(t, ed)
		known := writeKnownHosts(t, knownhosts.Line([]string{addr}, ed.PublicKey()))
		if err := dialWithHostKeyCheck(known, addr); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("connects when only one of the server's key types is known", func(t *testing.T) {
		addr := startTestSSHServer(t, ecdsaKey, ed)
		known := writeKnownHosts(t, knownhosts.Line([]string{addr}, ed.PublicKey()))
		if err := dialWithHostKeyCheck(known, addr); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("unknown server is refused", func(t *testing.T) {
		addr := startTestSSHServer(t, ed)
		known := writeKnownHosts(t, knownhosts.Line([]string{"other.example.com"}, ed.PublicKey()))
		err := dialWithHostKeyCheck(known, addr)
		if err == nil || !strings.Contains(err.Error(), "not in") {
			t.Fatalf("err = %v, want an unknown host key error", err)
		}
	})

	t.Run("changed key is refused", func(t *testing.T) {
		addr := startTestSSHServer(t, ed)
		known := writeKnownHosts(t, knownhosts.Line([]string{addr}, other.PublicKey()))
		err := dialWithHostKeyCheck(known, addr)
		if err == nil || !strings.Contains(err.Error(), "changed") {
			t.Fatalf("err = %v, want a changed host key error", err)
		}
	})
}
