package shortener

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
)

// CodeLength is the length of generated short codes (62^7 ≈ 3.5e12 combinations).
const CodeLength = 7

const base62 = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

// NewCode returns a random base62 code of CodeLength characters. It uses rejection sampling so
// every character is uniformly distributed.
func NewCode() (string, error) {
	out := make([]byte, 0, CodeLength)
	buf := make([]byte, 16)
	for len(out) < CodeLength {
		if _, err := rand.Read(buf); err != nil {
			return "", fmt.Errorf("generate code: %w", err)
		}
		for _, b := range buf {
			// 248 = 4*62: values above would bias the first characters.
			if b < 248 {
				out = append(out, base62[b%62])
				if len(out) == CodeLength {
					break
				}
			}
		}
	}
	return string(out), nil
}

// NewEditToken returns a random 256-bit token (hex) and its SHA-256 hash for storage.
func NewEditToken() (token string, hash []byte, err error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", nil, fmt.Errorf("generate token: %w", err)
	}
	token = hex.EncodeToString(b)
	return token, HashToken(token), nil
}

// HashToken returns the SHA-256 hash of an edit token.
func HashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// TokenMatches compares a presented token against a stored hash in constant time.
func TokenMatches(token string, storedHash []byte) bool {
	if token == "" || len(storedHash) != sha256.Size {
		return false
	}
	return subtle.ConstantTimeCompare(HashToken(token), storedHash) == 1
}
