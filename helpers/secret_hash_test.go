package helpers

import (
	"strings"
	"testing"
)

func TestSecretHashMatchesOnlyItsSecret(t *testing.T) {
	hash, err := HashSecret("the-real-secret")
	if err != nil {
		t.Fatalf("HashSecret: %s", err)
	}
	if !strings.HasPrefix(hash, "$argon2id$v=19$m=19456,t=2,p=1$") {
		t.Errorf("the hash %q is not argon2id with the default parameters", hash)
	}
	if strings.Contains(hash, "the-real-secret") {
		t.Errorf("the hash holds the secret")
	}
	if !SecretMatchesHash("the-real-secret", hash) {
		t.Errorf("the secret does not match its own hash")
	}
	for _, other := range []string{"the-new-secret", "", "the-real-secret ", "The-real-secret"} {
		if SecretMatchesHash(other, hash) {
			t.Errorf("%q matches the hash of another secret", other)
		}
	}
	again, err := HashSecret("the-real-secret")
	if err != nil {
		t.Fatalf("HashSecret: %s", err)
	}
	if again == hash {
		t.Errorf("two hashes of one secret are the same: the salt is not random")
	}
	if !SecretMatchesHash("the-real-secret", again) {
		t.Errorf("the secret does not match its second hash")
	}
}

// A long value (a policy setting's YAML) is hashed whole: bcrypt would cut it at 72 bytes.
func TestSecretHashUsesTheWholeSecret(t *testing.T) {
	long := strings.Repeat("a", 100)
	hash, err := HashSecret(long + "1")
	if err != nil {
		t.Fatalf("HashSecret: %s", err)
	}
	if SecretMatchesHash(long+"2", hash) {
		t.Errorf("two secrets that differ after byte 100 match")
	}
}

// What a state written before the hash existed, or a damaged or hand-edited one, holds matches nothing, so the plan
// sends the configured secret again; and a hash asking for an absurd cost is refused, not computed.
func TestSecretHashRefusesWhatItCannotRead(t *testing.T) {
	hash, err := HashSecret("s")
	if err != nil {
		t.Fatalf("HashSecret: %s", err)
	}
	parts := strings.Split(hash, "$")
	bad := map[string]string{
		"empty":         "",
		"not a hash":    "wcFMA36IeHul",
		"bcrypt":        "$2a$10$abcdefghijklmnopqrstuuJ0f8Gm0b9i7q1N7m0xqZr1o5q3vX9mW",
		"other version": strings.Replace(hash, "v=19", "v=16", 1),
		"no salt":       strings.Join([]string{"", parts[1], parts[2], parts[3], "", parts[5]}, "$"),
		"bad salt":      strings.Join([]string{"", parts[1], parts[2], parts[3], "!!", parts[5]}, "$"),
		"huge memory":   strings.Replace(hash, "m=19456", "m=4294967295", 1),
		"huge time":     strings.Replace(hash, "t=2", "t=100000", 1),
		"zero threads":  strings.Replace(hash, "p=1", "p=0", 1),
		"other key":     strings.Join([]string{"", parts[1], parts[2], parts[3], parts[4], "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"}, "$"),
		"extra field":   hash + "$x",
		"argon2i":       strings.Replace(hash, "argon2id", "argon2i", 1),
	}
	for name, h := range bad {
		if SecretMatchesHash("s", h) {
			t.Errorf("%s: %q matches", name, h)
		}
	}
}
