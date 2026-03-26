package common

import (
	"crypto/subtle"
	"net/http"
	"strings"
)

const (
	FreeTokenAPIKeyHeader   = "X-Free-Token-API-Key"
	FreeTokenFallbackAPIKey = "X-API-Key"
)

func IsOtherUserCreationDisabled() bool {
	return DisableOtherUserCreation
}

func GetFreeTokenRequestAPIKey(header http.Header) string {
	if header == nil {
		return ""
	}
	key := strings.TrimSpace(header.Get(FreeTokenAPIKeyHeader))
	if key != "" {
		return key
	}
	return strings.TrimSpace(header.Get(FreeTokenFallbackAPIKey))
}

func ValidateFreeTokenRequestAPIKey(header http.Header) (provided bool, valid bool) {
	requestKey := GetFreeTokenRequestAPIKey(header)
	if requestKey == "" {
		return false, false
	}
	expectedKey := strings.TrimSpace(FreeTokenAPIKey)
	if expectedKey == "" {
		return true, false
	}
	return true, subtle.ConstantTimeCompare([]byte(requestKey), []byte(expectedKey)) == 1
}
