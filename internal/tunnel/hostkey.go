package tunnel

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// Codes identify HostKeyError on the frontend.
const (
	CodeHostKeyUnknown  = "ssh_host_key_unknown"
	CodeHostKeyMismatch = "ssh_host_key_mismatch"
)

const certAuthorityMarker = "@cert-authority"

// HostKeyError reports a server key the user has to accept before connecting:
// either no key is recorded for the host, or a different one is.
type HostKeyError struct {
	Code    string `json:"code"`
	Address string `json:"address"`
	// Via is the jump host the server was reached through, if any.
	Via               string   `json:"via"`
	KeyType           string   `json:"keyType"`
	Fingerprint       string   `json:"fingerprint"`
	KnownFingerprints []string `json:"knownFingerprints"`
}

func (e *HostKeyError) Error() string {
	state := "unknown SSH host key"
	if e.Code == CodeHostKeyMismatch {
		state = "SSH host key mismatch"
	}
	return fmt.Sprintf("%s for %s: server sent %s %s", state, e.Address, e.KeyType, e.Fingerprint)
}

// HostKeys verifies SSH server keys. Keys the user accepts are recorded in the
// application's own known_hosts files; the user's OpenSSH files are consulted
// but never modified.
type HostKeys struct {
	mu       sync.Mutex
	path     string
	readOnly []string
	// pending holds rejected keys so Trust only accepts a key a server really sent.
	pending map[string]ssh.PublicKey
}

// NewHostKeys records keys in path and also trusts entries of the readOnly files.
func NewHostKeys(path string, readOnly ...string) *HostKeys {
	return &HostKeys{path: path, readOnly: readOnly, pending: make(map[string]ssh.PublicKey)}
}

// Trust records the rejected key with this fingerprint as the key of address.
// via must be the value HostKeyError reported.
func (h *HostKeys) Trust(address, via, fingerprint string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	id := pendingID(address, via, fingerprint)
	key, ok := h.pending[id]
	if !ok {
		return fmt.Errorf("no pending SSH host key for %s", address)
	}
	if err := record(h.appFile(via), address, key); err != nil {
		return err
	}
	delete(h.pending, id)
	return nil
}

func pendingID(address, via, fingerprint string) string {
	return strings.Join([]string{address, via, fingerprint}, "\x00")
}

// appFile is the application file for hosts reached through via. Each jump host
// has its own, because the same private address behind two of them names two
// different servers.
func (h *HostKeys) appFile(via string) string {
	if via == "" {
		return h.path
	}
	sum := sha256.Sum256([]byte(via))
	return h.path + "-via-" + hex.EncodeToString(sum[:8])
}

func (h *HostKeys) load(via string) (*knownHostsDB, error) {
	return loadKnownHosts(append([]string{h.appFile(via)}, h.readOnly...))
}

// callback returns the ssh.HostKeyCallback for a server reached through via.
func (h *HostKeys) callback(via string) ssh.HostKeyCallback {
	return func(address string, remote net.Addr, key ssh.PublicKey) error {
		return h.verify(via, address, remote, key)
	}
}

func (h *HostKeys) verify(via, address string, remote net.Addr, key ssh.PublicKey) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	db, err := h.load(via)
	if err != nil {
		return err
	}
	if cert, ok := key.(*ssh.Certificate); ok {
		if db.check(address, remote, cert) == nil {
			return nil
		}
		var revoked *knownhosts.RevokedError
		if err := db.check(address, remote, cert.SignatureKey); errors.As(err, &revoked) {
			return err
		}
		// Like OpenSSH, treat an unacceptable certificate as its plain key.
		key = cert.Key
	}
	known, err := db.lookup(address, remote, key)
	if err != nil {
		return err
	}
	if known.match {
		return nil
	}
	rejected := &HostKeyError{
		Code:              CodeHostKeyUnknown,
		Address:           address,
		Via:               via,
		KeyType:           key.Type(),
		Fingerprint:       ssh.FingerprintSHA256(key),
		KnownFingerprints: []string{},
	}
	for _, k := range known.keys {
		rejected.Code = CodeHostKeyMismatch
		if fp := ssh.FingerprintSHA256(k); !slices.Contains(rejected.KnownFingerprints, fp) {
			rejected.KnownFingerprints = append(rejected.KnownFingerprints, fp)
		}
	}
	h.pending[pendingID(address, via, rejected.Fingerprint)] = key
	return rejected
}

// algorithms lists host key algorithms, preferring what can be verified:
// certificates when an authority is configured for address, then the key types
// already recorded. Without this a server holding several keys could answer with
// an unrecorded type and look like a mismatch.
func (h *HostKeys) algorithms(address, via string) ([]string, error) {
	// A throwaway key matches nothing, so lookup returns every recorded key.
	probe, err := ssh.NewPublicKey(ed25519.PublicKey(make([]byte, ed25519.PublicKeySize)))
	if err != nil {
		return nil, err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	db, err := h.load(via)
	if err != nil {
		return nil, err
	}
	known, err := db.lookup(address, &net.TCPAddr{IP: net.IPv4zero}, probe)
	if err != nil {
		return nil, err
	}
	var out []string
	add := func(names ...string) {
		for _, name := range names {
			if !slices.Contains(out, name) {
				out = append(out, name)
			}
		}
	}
	if known.authority {
		add(ssh.CertAlgoED25519v01, ssh.CertAlgoECDSA256v01, ssh.CertAlgoECDSA384v01, ssh.CertAlgoECDSA521v01,
			ssh.CertAlgoRSASHA256v01, ssh.CertAlgoRSASHA512v01, ssh.CertAlgoRSAv01)
	}
	for _, k := range known.keys {
		if k.Type() == ssh.KeyAlgoRSA {
			add(ssh.KeyAlgoRSASHA256, ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSA)
		} else {
			add(k.Type())
		}
	}
	add(ssh.KeyAlgoED25519, ssh.KeyAlgoECDSA256, ssh.KeyAlgoECDSA384, ssh.KeyAlgoECDSA521,
		ssh.KeyAlgoRSASHA256, ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSA)
	return out, nil
}

// knownHostsDB is the content of several known_hosts files.
type knownHostsDB struct {
	check ssh.HostKeyCallback
	// lines holds each file's content under the name check reports it by.
	lines map[string][]string
}

type lookupResult struct {
	match     bool
	authority bool            // a certificate authority is configured for the host
	keys      []ssh.PublicKey // recorded host keys that differ from the presented one
}

// lookup checks a plain host key. A match in any file is enough.
func (db *knownHostsDB) lookup(address string, remote net.Addr, key ssh.PublicKey) (lookupResult, error) {
	var out lookupResult
	err := db.check(address, remote, key)
	if err == nil {
		out.match = true
		return out, nil
	}
	var keyErr *knownhosts.KeyError
	if !errors.As(err, &keyErr) {
		// Revoked keys end up here and cannot be overridden.
		return out, err
	}
	for _, k := range keyErr.Want {
		// The library lists authority keys next to host keys; they are not
		// something a plain host key can be compared with.
		line := db.lines[k.Filename][k.Line-1]
		if strings.HasPrefix(strings.TrimLeft(line, " \t"), certAuthorityMarker) {
			out.authority = true
			continue
		}
		out.keys = append(out.keys, k.Key)
	}
	return out, nil
}

// loadKnownHosts reads the files that exist. Lines that cannot be parsed are
// skipped, as OpenSSH does. The knownhosts package only reads files and fails on
// the first bad line, so it is given cleaned copies.
func loadKnownHosts(files []string) (*knownHostsDB, error) {
	dir, err := os.MkdirTemp("", "known_hosts")
	if err != nil {
		return nil, fmt.Errorf("read known hosts: %w", err)
	}
	defer os.RemoveAll(dir)

	db := &knownHostsDB{lines: make(map[string][]string)}
	var copies []string
	write := func(name string) error {
		return os.WriteFile(name, []byte(strings.Join(db.lines[name], "\n")), 0o600)
	}
	for i, file := range files {
		data, err := os.ReadFile(file)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("read known hosts: %w", err)
		}
		name := filepath.Join(dir, strconv.Itoa(i))
		db.lines[name] = strings.Split(string(data), "\n")
		if err := write(name); err != nil {
			return nil, fmt.Errorf("read known hosts: %w", err)
		}
		copies = append(copies, name)
	}
	for {
		db.check, err = knownhosts.New(copies...)
		if err == nil {
			return db, nil
		}
		name, index, ok := db.badLine(err)
		if !ok {
			return nil, fmt.Errorf("read known hosts: %w", err)
		}
		db.lines[name][index] = ""
		if err := write(name); err != nil {
			return nil, fmt.Errorf("read known hosts: %w", err)
		}
	}
}

// badLine locates the line named by a "knownhosts: <file>:<line>: ..." error.
func (db *knownHostsDB) badLine(err error) (string, int, bool) {
	for name, lines := range db.lines {
		rest, ok := strings.CutPrefix(err.Error(), "knownhosts: "+name+":")
		if !ok {
			continue
		}
		number, _, _ := strings.Cut(rest, ":")
		n, convErr := strconv.Atoi(number)
		// An already blanked line would loop forever.
		if convErr != nil || n < 1 || n > len(lines) || lines[n-1] == "" {
			break
		}
		return name, n - 1, true
	}
	return "", 0, false
}

// record rewrites file so address has exactly this key.
func record(file, address string, key ssh.PublicKey) error {
	data, err := os.ReadFile(file)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("read known hosts: %w", err)
	}
	host := knownhosts.Normalize(address)
	var out bytes.Buffer
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 || fields[0] == host {
			continue
		}
		out.WriteString(line + "\n")
	}
	out.WriteString(knownhosts.Line([]string{address}, key) + "\n")

	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return fmt.Errorf("write known hosts: %w", err)
	}
	tmp := file + ".tmp"
	if err := os.WriteFile(tmp, out.Bytes(), 0o600); err != nil {
		return fmt.Errorf("write known hosts: %w", err)
	}
	if err := os.Rename(tmp, file); err != nil {
		return fmt.Errorf("write known hosts: %w", err)
	}
	return nil
}
