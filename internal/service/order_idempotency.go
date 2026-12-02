package service

import "fmt"

const (
	minClientRequestIDLength = 16
	maxClientRequestIDLength = 64
)

// ValidateClientRequestID validates an optional securities order idempotency key.
func ValidateClientRequestID(id string) error {
	if len(id) == 0 {
		return nil
	}
	if len(id) < minClientRequestIDLength || len(id) > maxClientRequestIDLength {
		return fmt.Errorf("client-request-id must contain %d–%d ASCII letters, digits, hyphens or underscores", minClientRequestIDLength, maxClientRequestIDLength)
	}
	for _, char := range id {
		if !validClientRequestIDCharacter(char) {
			return fmt.Errorf("client-request-id must contain %d–%d ASCII letters, digits, hyphens or underscores", minClientRequestIDLength, maxClientRequestIDLength)
		}
	}
	return nil
}

func validClientRequestIDCharacter(char rune) bool {
	return char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z' ||
		char >= '0' && char <= '9' || char == '-' || char == '_'
}
