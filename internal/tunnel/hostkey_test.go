package tunnel

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

func newSigner(t *testing.T) ssh.Signer {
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

// serveSSH accepts password logins, forwards direct-tcpip channels and presents
// the given host keys.
func serveSSH(t *testing.T, hostKeys ...ssh.Signer) Config {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			cfg := &ssh.ServerConfig{PasswordCallback: func(ssh.ConnMetadata, []byte) (*ssh.Permissions, error) {
				return nil, nil
			}}
			for _, key := range hostKeys {
				cfg.AddHostKey(key)
			}
			go func() {
				_, chans, reqs, err := ssh.NewServerConn(conn, cfg)
				if err != nil {
					_ = conn.Close()
					return
				}
				go ssh.DiscardRequests(reqs)
				for ch := range chans {
					go forward(ch)
				}
			}()
		}
	}()
	host, port, err := net.SplitHostPort(ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	return Config{Host: host, Port: port, User: "u", Auth: AuthPassword, Password: "p"}
}

func forward(request ssh.NewChannel) {
	var target struct {
		Host       string
		Port       uint32
		OriginHost string
		OriginPort uint32
	}
	if request.ChannelType() != "direct-tcpip" || ssh.Unmarshal(request.ExtraData(), &target) != nil {
		_ = request.Reject(ssh.Prohibited, "test")
		return
	}
	conn, err := net.Dial("tcp", net.JoinHostPort(target.Host, strconv.Itoa(int(target.Port))))
	if err != nil {
		_ = request.Reject(ssh.ConnectionFailed, err.Error())
		return
	}
	channel, reqs, err := request.Accept()
	if err != nil {
		_ = conn.Close()
		return
	}
	go ssh.DiscardRequests(reqs)
	go func() { _, _ = io.Copy(channel, conn); _ = channel.Close() }()
	_, _ = io.Copy(conn, channel)
	_ = conn.Close()
}

func dial(t *testing.T, cfg Config) error {
	t.Helper()
	client, err := Open(context.Background(), cfg)
	if err == nil {
		_ = client.Close()
	}
	return err
}

func address(cfg Config) string { return net.JoinHostPort(cfg.Host, cfg.Port) }

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func hostLine(cfg Config, key ssh.PublicKey) string {
	return knownhosts.Line([]string{address(cfg)}, key) + "\n"
}

// rejection requires err to be a HostKeyError with this code and server key.
func rejection(t *testing.T, err error, code string, key ssh.PublicKey) *HostKeyError {
	t.Helper()
	var rejected *HostKeyError
	if !errors.As(err, &rejected) {
		t.Fatalf("expected %s, got %v", code, err)
	}
	if rejected.Code != code || rejected.Fingerprint != ssh.FingerprintSHA256(key) {
		t.Fatalf("rejection = %+v", rejected)
	}
	return rejected
}

func trust(t *testing.T, keys *HostKeys, rejected *HostKeyError) {
	t.Helper()
	if err := keys.Trust(rejected.Address, rejected.Via, rejected.Fingerprint); err != nil {
		t.Fatal(err)
	}
}

func TestHostKeyUnknownThenMismatchThenTrusted(t *testing.T) {
	first, second := newSigner(t), newSigner(t)
	cfg := serveSSH(t, first)
	path := filepath.Join(t.TempDir(), "sub", "known_hosts")
	cfg.HostKeys = NewHostKeys(path)

	unknown := rejection(t, dial(t, cfg), CodeHostKeyUnknown, first.PublicKey())
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("recorded without consent: %v", err)
	}
	if err := cfg.HostKeys.Trust(unknown.Address, "", "SHA256:other"); err == nil {
		t.Fatal("trusted a fingerprint no server sent")
	}
	trust(t, cfg.HostKeys, unknown)
	if err := dial(t, cfg); err != nil {
		t.Fatalf("known key: %v", err)
	}

	changed := serveSSH(t, second)
	changed.HostKeys = cfg.HostKeys
	writeFile(t, path, hostLine(changed, first.PublicKey()))
	mismatch := rejection(t, dial(t, changed), CodeHostKeyMismatch, second.PublicKey())
	if len(mismatch.KnownFingerprints) != 1 || mismatch.KnownFingerprints[0] != ssh.FingerprintSHA256(first.PublicKey()) {
		t.Fatalf("known = %v", mismatch.KnownFingerprints)
	}
	trust(t, cfg.HostKeys, mismatch)
	if err := dial(t, changed); err != nil {
		t.Fatalf("after trust: %v", err)
	}
}

func TestHostKeyReadOnlyFile(t *testing.T) {
	signer := newSigner(t)
	cfg := serveSSH(t, signer)
	dir := t.TempDir()
	system := filepath.Join(dir, "system")
	line := hostLine(cfg, newSigner(t).PublicKey())
	writeFile(t, system, line)
	cfg.HostKeys = NewHostKeys(filepath.Join(dir, "app"), system)

	trust(t, cfg.HostKeys, rejection(t, dial(t, cfg), CodeHostKeyMismatch, signer.PublicKey()))
	if err := dial(t, cfg); err != nil {
		t.Fatalf("after trust: %v", err)
	}
	got, err := os.ReadFile(system)
	if err != nil || string(got) != line {
		t.Fatalf("read-only file changed: %q %v", got, err)
	}
}

func TestHostKeyBadLinesSkipped(t *testing.T) {
	signer := newSigner(t)
	cfg := serveSSH(t, signer)
	dir := t.TempDir()
	system := filepath.Join(dir, "system")
	writeFile(t, system, "garbage\n# comment\nhost ssh-ed25519 not-base64\n@bogus x y z\n"+hostLine(cfg, signer.PublicKey()))
	cfg.HostKeys = NewHostKeys(filepath.Join(dir, "app"), system)

	if err := dial(t, cfg); err != nil {
		t.Fatal(err)
	}
}

func TestHostKeyCertificateAuthority(t *testing.T) {
	authority, host := newSigner(t), newSigner(t)
	certSigner := func(ca ssh.Signer) ssh.Signer {
		cert := &ssh.Certificate{
			Key:             host.PublicKey(),
			CertType:        ssh.HostCert,
			ValidPrincipals: []string{"127.0.0.1"},
			ValidBefore:     ssh.CertTimeInfinity,
		}
		if err := cert.SignCert(rand.Reader, ca); err != nil {
			t.Fatal(err)
		}
		signer, err := ssh.NewCertSigner(cert, host)
		if err != nil {
			t.Fatal(err)
		}
		return signer
	}
	dir := t.TempDir()
	system := filepath.Join(dir, "system")
	app := filepath.Join(dir, "app")
	keys := NewHostKeys(app, system)
	configure := func(cfg Config) Config {
		cfg.HostKeys = keys
		writeFile(t, system, "@cert-authority "+hostLine(cfg, authority.PublicKey()))
		return cfg
	}

	signed := configure(serveSSH(t, host, certSigner(authority)))
	if err := dial(t, signed); err != nil {
		t.Fatalf("certificate from the authority: %v", err)
	}
	if _, err := os.Stat(app); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("certificate host was recorded: %v", err)
	}

	// A server without a certificate is unknown, not a changed key.
	plain := configure(serveSSH(t, host))
	rejection(t, dial(t, plain), CodeHostKeyUnknown, host.PublicKey())

	foreign := configure(serveSSH(t, host, certSigner(newSigner(t))))
	trust(t, keys, rejection(t, dial(t, foreign), CodeHostKeyUnknown, host.PublicKey()))
	if err := dial(t, foreign); err != nil {
		t.Fatalf("after trusting the plain key: %v", err)
	}
}

func TestHostKeyPerJumpHost(t *testing.T) {
	bastion, target := newSigner(t), newSigner(t)
	jump := serveSSH(t, bastion)
	cfg := serveSSH(t, target)
	path := filepath.Join(t.TempDir(), "known_hosts")
	keys := NewHostKeys(path)
	jump.HostKeys, cfg.HostKeys = keys, keys
	// The direct address already has another key on record.
	writeFile(t, path, hostLine(cfg, newSigner(t).PublicKey()))

	connect := func() error {
		hop, err := Open(context.Background(), jump)
		if err != nil {
			return err
		}
		client, err := OpenVia(context.Background(), hop, cfg)
		if err == nil {
			_ = client.Close()
		}
		return err
	}
	trust(t, keys, rejection(t, connect(), CodeHostKeyUnknown, bastion.PublicKey()))
	rejected := rejection(t, connect(), CodeHostKeyUnknown, target.PublicKey())
	if rejected.Via != address(jump) {
		t.Fatalf("via = %q", rejected.Via)
	}
	trust(t, keys, rejected)
	if err := connect(); err != nil {
		t.Fatalf("through the jump host: %v", err)
	}
	rejection(t, dial(t, cfg), CodeHostKeyMismatch, target.PublicKey())
}

func TestOpenWithoutHostKeysFails(t *testing.T) {
	signer := newSigner(t)
	if err := dial(t, serveSSH(t, signer)); err == nil {
		t.Fatal("connected without host key verification")
	}
}
