package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
)

// argon2id parameters. Stored format:
// $tubargon2$v=1$t=<time>$m=<memoryKiB>$p=<threads>$<salt>$<hash>
const (
	argonTime    = 1
	argonMemory  = 64 * 1024
	argonThreads = 4
	argonKeyLen  = 32
	saltLen      = 16
)

// HashPassword returns an encoded argon2id hash for pw.
func HashPassword(pw string) (string, error) {
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate salt: %w", err)
	}
	key := argon2.IDKey([]byte(pw), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	return fmt.Sprintf("$tubargon2$v=1$t=%d$m=%d$p=%d$%s$%s",
		argonTime, argonMemory, argonThreads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key)), nil
}

// VerifyPassword reports whether pw matches the encoded hash.
func VerifyPassword(encoded, pw string) bool {
	parts := strings.Split(encoded, "$")
	// ["", "tubargon2", "v=1", "t=1", "m=65536", "p=4", salt, hash]
	if len(parts) != 8 || parts[1] != "tubargon2" {
		return false
	}
	var (
		time_   uint32
		memory  uint32
		threads uint8
	)
	if _, err := fmt.Sscanf(parts[3], "t=%d", &time_); err != nil {
		return false
	}
	if _, err := fmt.Sscanf(parts[4], "m=%d", &memory); err != nil {
		return false
	}
	if _, err := fmt.Sscanf(parts[5], "p=%d", &threads); err != nil {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[6])
	if err != nil {
		return false
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[7])
	if err != nil {
		return false
	}
	got := argon2.IDKey([]byte(pw), salt, time_, memory, threads, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}
