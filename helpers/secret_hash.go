package helpers

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
)

// A secret saved encrypted with a pgp_key cannot be compared with the configured one: the provider has the public key
// only, and each encryption of the same text differs. So beside it the state keeps a salted, slow hash of the secret,
// and a plan checks the configured secret against that hash to see whether it changed.
//
// The hash is argon2id, written in the PHC string form
//
//	$argon2id$v=19$m=<KiB>,t=<passes>,p=<threads>$<salt>$<key>
//
// so the parameters travel with it and can be raised later without breaking hashes already in a state file.

// SecretHashParams are the argon2id cost parameters a new hash is made with: OWASP's minimum for argon2id (19 MiB, two
// passes, one thread). Tests may lower them; a hash is always checked with the parameters written in it.
var SecretHashParams = struct {
	Memory  uint32 // KiB
	Time    uint32
	Threads uint8
}{Memory: 19 * 1024, Time: 2, Threads: 1}

const (
	secretHashSaltLen = 16
	secretHashKeyLen  = 32
	// The most a stored hash may ask for, so a hand-edited state file cannot make a plan take minutes or gigabytes.
	secretHashMaxMemory = 1024 * 1024 // 1 GiB, in KiB
	secretHashMaxTime   = 64
)

// HashSecret returns a salted argon2id hash of secret, in PHC string form.
func HashSecret(secret string) (string, error) {
	salt := make([]byte, secretHashSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("making a salt for the secret's hash: %w", err)
	}
	p := SecretHashParams
	key := argon2.IDKey([]byte(secret), salt, p.Time, p.Memory, p.Threads, secretHashKeyLen)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, p.Memory, p.Time, p.Threads,
		base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(key)), nil
}

// SecretMatchesHash reports whether secret is the one hash was made from. An empty or unreadable hash matches nothing,
// so a state written before the hash existed, or a damaged one, reads as a changed secret.
func SecretMatchesHash(secret, hash string) bool {
	parts := strings.Split(hash, "$")
	// "", "argon2id", "v=19", "m=..,t=..,p=..", salt, key
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" {
		return false
	}
	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return false
	}
	var memory, time uint32
	var threads uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &time, &threads); err != nil {
		return false
	}
	if memory == 0 || memory > secretHashMaxMemory || time == 0 || time > secretHashMaxTime || threads == 0 {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(salt) == 0 {
		return false
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(want) == 0 || len(want) > 64 {
		return false
	}
	got := argon2.IDKey([]byte(secret), salt, time, memory, threads, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}
