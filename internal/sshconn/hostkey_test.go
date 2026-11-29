package sshconn

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

func testHostCertificateSigner(t *testing.T) ssh.Signer {
	t.Helper()
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(private)
	if err != nil {
		t.Fatal(err)
	}
	return signer
}

func TestHostCertificateTrustChecksValidityBeforePins(t *testing.T) {
	const host = "host.example"
	address := net.JoinHostPort(host, "22")
	remote := &net.TCPAddr{IP: net.IPv4(192, 0, 2, 10), Port: 22}
	ca, otherCA, hostKey := testHostCertificateSigner(t), testHostCertificateSigner(t), testHostCertificateSigner(t)
	now := time.Now()
	certificate := func(principal string, before time.Time) *ssh.Certificate {
		t.Helper()
		cert := &ssh.Certificate{
			Key: hostKey.PublicKey(), CertType: ssh.HostCert, ValidPrincipals: []string{principal},
			ValidAfter: uint64(now.Add(-2 * time.Hour).Unix()), ValidBefore: uint64(before.Unix()),
		}
		if err := cert.SignCert(rand.Reader, ca); err != nil {
			t.Fatal(err)
		}
		return cert
	}
	valid, expired := certificate(host, now.Add(time.Hour)), certificate(host, now.Add(-time.Hour))
	line := func(marker string, key ssh.PublicKey) string {
		return marker + knownhosts.Line([]string{host}, key) + "\n"
	}
	for _, test := range []struct {
		name, known   string
		cert          *ssh.Certificate
		trust, prompt bool
	}{
		{"unknown valid certificate", "", valid, false, true},
		{"exact pin", line("", valid), valid, true, false},
		{"trusted CA", line("@cert-authority ", ca.PublicKey()), valid, true, false},
		{"different configured CA", line("@cert-authority ", otherCA.PublicKey()) + line("", valid), valid, false, false},
		{"expired pin", line("", expired), expired, false, false},
		{"incorrect principal", "", certificate("other.example", now.Add(time.Hour)), false, false},
		{"revoked CA", line("@revoked ", ca.PublicKey()), valid, false, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "known_hosts")
			if err := os.WriteFile(file, []byte(test.known), 0o600); err != nil {
				t.Fatal(err)
			}
			keys, err := newHostKeys(file)
			if err != nil {
				t.Fatal(err)
			}
			err = keys.callback(address, remote, test.cert)
			var keyError *knownhosts.KeyError
			if (err == nil) != test.trust || errors.As(err, &keyError) != test.prompt {
				t.Fatalf("certificate trust returned %v", err)
			}
		})
	}
}

// A Windows IPv6 link-local zone is the network adapter's friendly name, and
// names may contain brackets. knownhosts' check parses the remote address even
// when the dial hostname is present, so a zone the parser cannot read used to
// fail the handshake before the known-hosts lookup.
func TestVerifyHostKeyAcceptsABracketedIPv6Zone(t *testing.T) {
	public, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.NewPublicKey(public)
	if err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(t.TempDir(), "known_hosts")
	line := knownhosts.Line([]string{"host.example"}, key) + "\n"
	if err := os.WriteFile(path, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	keys, err := newHostKeys(path)
	if err != nil {
		t.Fatal(err)
	}

	remote := &net.TCPAddr{
		IP:   net.ParseIP("fe80::1234:5678:9abc:def0"),
		Port: 22,
		Zone: "Example VPN Adapter [0123456789abcdef]",
	}
	if _, _, err := net.SplitHostPort(remote.String()); err == nil {
		t.Fatal("the test address parses; it does not cover a bracketed zone")
	}

	var conn Conn
	if err := conn.verifyHostKey(keys, "host.example:22", remote, key); err != nil {
		t.Fatalf("verifyHostKey = %v", err)
	}
}
