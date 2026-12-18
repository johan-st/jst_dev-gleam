package who

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"runtime/debug"
	"strings"
	"sync"

	"golang.org/x/crypto/argon2"
)

// V1 fixes the pepper version and cost parameters. Never accept arbitrary
// memory or iteration counts from a stored record.
const passwordV1 = "argon2id$v=19$m=65536,t=3,p=4$hmac-sha256-v1$"

type passwordHasher struct {
	pepper [32]byte
	mu     sync.Mutex
}

func newPasswordHasher(encoded string) (*passwordHasher, error) {
	pepper, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil || len(pepper) != 32 || base64.StdEncoding.EncodeToString(pepper) != encoded {
		return nil, fmt.Errorf("PASSWORD_PEPPER_V1 must be 32 random bytes encoded in standard base64")
	}
	return &passwordHasher{pepper: [32]byte(pepper)}, nil
}

func (h *passwordHasher) derive(password string, salt []byte) []byte {
	// Serialize 64 MiB Argon2 allocations across the who service's handlers.
	h.mu.Lock()
	defer h.mu.Unlock()
	// On the 256 MiB Machines even two retained workspaces can stall the
	// server. Return the memory to the OS before allowing the next hash.
	defer debug.FreeOSMemory()
	key := argon2.IDKey([]byte(password), salt, 3, 64*1024, 4, 32)
	defer clear(key)
	mac := hmac.New(sha256.New, h.pepper[:])
	mac.Write(key)
	return mac.Sum(nil)
}

func (h *passwordHasher) hash(password string) (string, error) {
	if password == "" {
		return "", fmt.Errorf("password is required")
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate password salt: %w", err)
	}
	tag := h.derive(password, salt)
	return passwordV1 + base64.RawStdEncoding.EncodeToString(salt) + "$" +
		base64.RawStdEncoding.EncodeToString(tag), nil
}

func (h *passwordHasher) verify(password, stored string) bool {
	if password == "" {
		return false
	}
	fields, current := strings.CutPrefix(stored, passwordV1)
	if !current {
		return false
	}
	saltText, tagText, ok := strings.Cut(fields, "$")
	enc := base64.RawStdEncoding.Strict()
	if !ok || len(saltText) != enc.EncodedLen(16) || len(tagText) != enc.EncodedLen(sha256.Size) {
		return false
	}
	salt, err := enc.DecodeString(saltText)
	if err != nil || len(salt) != 16 {
		return false
	}
	tag, err := enc.DecodeString(tagText)
	if err != nil || len(tag) != sha256.Size {
		return false
	}
	return hmac.Equal(h.derive(password, salt), tag)
}
