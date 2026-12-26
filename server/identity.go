package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/crypto/argon2"
)

// Server identity. The Ed25519 key is the trust anchor clients pin on first
// connect; it lives beside the database and is never sent anywhere except
// its public half.

type Identity struct {
	priv ed25519.PrivateKey
	pub  ed25519.PublicKey
}

func LoadOrCreateIdentity(path string) (*Identity, error) {
	if raw, err := os.ReadFile(path); err == nil {
		if len(raw) != ed25519.SeedSize {
			return nil, fmt.Errorf("identity file %s has wrong size %d", path, len(raw))
		}
		priv := ed25519.NewKeyFromSeed(raw)
		return &Identity{priv: priv, pub: priv.Public().(ed25519.PublicKey)}, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	seed := make([]byte, ed25519.SeedSize)
	if _, err := rand.Read(seed); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	// 0600: the key is the server's whole identity.
	if err := os.WriteFile(path, seed, 0o600); err != nil {
		return nil, err
	}
	priv := ed25519.NewKeyFromSeed(seed)
	return &Identity{priv: priv, pub: priv.Public().(ed25519.PublicKey)}, nil
}

func (id *Identity) PubKeyHex() string { return hex.EncodeToString(id.pub) }

// Fingerprint is a human-checkable rendering: SHA-256 of the public key,
// hex, in groups of four. Clients show it so users can compare out of band.
func (id *Identity) Fingerprint() string {
	sum := sha256.Sum256(id.pub)
	h := strings.ToUpper(hex.EncodeToString(sum[:16]))
	var b strings.Builder
	for i := 0; i < len(h); i += 4 {
		if i > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(h[i : i+4])
	}
	return b.String()
}

// SignHello signs the transcript that binds this handshake to the client's
// nonce and the authenticated username, so a captured hello_ok cannot be
// replayed at a different user or in another session.
func (id *Identity) SignHello(clientNonce, serverNonce, username string) string {
	msg := transcript(clientNonce, serverNonce, username)
	return hex.EncodeToString(ed25519.Sign(id.priv, []byte(msg)))
}

func transcript(clientNonce, serverNonce, username string) string {
	return "weftchat-hello-v1|" + clientNonce + "|" + serverNonce + "|" + username
}

// ---------------------------------------------------------------------------
// Passwords: Argon2id, with parameters stored alongside the hash so they can
// be raised later without invalidating existing accounts.
// ---------------------------------------------------------------------------

func hashPassword(password string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	// 32 MiB / t=2 is still well above interactive-cracking territory for a
	// chat server, but keeps a login under ~30 ms on a laptop. The parameters
	// are stored in the hash, so raising them later does not lock anyone out.
	const (
		timeCost = 2
		memory   = 32 * 1024 // KiB
		threads  = 2
		keyLen   = 32
	)
	sum := argon2.IDKey([]byte(password), salt, timeCost, memory, threads, keyLen)
	return fmt.Sprintf("argon2id$v=19$m=%d,t=%d,p=%d$%s$%s",
		memory, timeCost, threads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(sum)), nil
}

func verifyPassword(encoded, password string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "argon2id" {
		return false
	}
	var memory uint32
	var timeCost uint32
	var threads uint8
	if _, err := fmt.Sscanf(parts[2], "m=%d,t=%d,p=%d", &memory, &timeCost, &threads); err != nil {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil {
		return false
	}
	got := argon2.IDKey([]byte(password), salt, timeCost, memory, threads, uint32(len(want)))
	return constantTimeEqual(got, want)
}

func constantTimeEqual(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	var v byte
	for i := range a {
		v |= a[i] ^ b[i]
	}
	return v == 0
}

// ---------------------------------------------------------------------------
// Session tokens
// ---------------------------------------------------------------------------

func newToken() (plain string, hash string, err error) {
	raw := make([]byte, 32)
	if _, err = rand.Read(raw); err != nil {
		return "", "", err
	}
	plain = base64.RawURLEncoding.EncodeToString(raw)
	return plain, tokenHash(plain), nil
}

func tokenHash(plain string) string {
	sum := sha256.Sum256([]byte(plain))
	return hex.EncodeToString(sum[:])
}

func randomHex(n int) string {
	raw := make([]byte, n)
	if _, err := rand.Read(raw); err != nil {
		// crypto/rand failing is not a recoverable condition for a server
		// that derives nonces from it.
		panic("crypto/rand failed: " + err.Error())
	}
	return hex.EncodeToString(raw)
}
