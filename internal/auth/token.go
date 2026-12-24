package auth

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"
)

// tokenExpiryBuffer is subtracted from the actual expiry to trigger
// proactive refresh before the token truly expires.
const tokenExpiryBuffer = 30 * time.Second

var deleteLegacyToken = DeleteFromKeyring

const missingRefreshTokenMessage = "missing refresh token"

// TokenStore holds the persisted authentication state.
type TokenStore struct {
	AccessToken      string         `json:"access_token"`
	RefreshToken     string         `json:"refresh_token"`
	ExpiresAt        time.Time      `json:"expires_at"`
	LoggedInAt       time.Time      `json:"logged_in_at,omitempty"`
	ClientName       string         `json:"client_name"`
	ClientID         string         `json:"client_id"`
	Scope            string         `json:"scope,omitempty"`
	ScopeReported    bool           `json:"scope_reported,omitempty"`
	Account          AccountInfo    `json:"account,omitempty"`
	Permissions      PermissionInfo `json:"permissions"`
	QuotePermissions []string       `json:"quote_permissions,omitempty"`
}

// AccountInfo contains account metadata available locally from OAuth2.
type AccountInfo struct {
	FutuID              string   `json:"futu_id,omitempty"`
	MemberID            string   `json:"member_id,omitempty"`
	AccountID           string   `json:"account_id,omitempty"`
	AccountNo           string   `json:"account_no,omitempty"`
	AccountType         string   `json:"account_type,omitempty"`
	AccountChannel      string   `json:"account_channel,omitempty"`
	Name                string   `json:"name,omitempty"`
	ActivatedPackages   []string `json:"activated_packages,omitempty"`
	UnactivatedPackages []string `json:"unactivated_packages,omitempty"`
}

// PermissionInfo records locally known OAuth and account permissions.
type PermissionInfo struct {
	Quote        bool `json:"quote"`
	Trade        bool `json:"trade"`
	TradeChecked bool `json:"trade_checked,omitempty"`
}

// Save persists the token to an AES-GCM encrypted file.
func (t *TokenStore) Save(path string) error {
	return withTokenFileLock(path, func() error { return t.saveLocked(path) })
}

func (t *TokenStore) saveLocked(path string) error {
	data, err := json.Marshal(t)
	if err != nil {
		return fmt.Errorf("marshal token: %w", err)
	}
	if err := encryptAndSaveLocked(path, data); err != nil {
		return fmt.Errorf("save token file: %w", err)
	}
	return nil
}

// LoadToken reads and decrypts a token file.
func LoadToken(path string) (*TokenStore, error) {
	data, err := DecryptAndLoad(path)
	if err == nil {
		return unmarshalToken(data)
	}
	return migrateTokenFromKeyring(path, err)
}

func migrateTokenFromKeyring(path string, fileErr error) (*TokenStore, error) {
	if _, err := LoadFromKeyring(); err != nil {
		return nil, fmt.Errorf("load token file: %w", fileErr)
	}
	var store *TokenStore
	err := withTokenFileLock(path, func() error {
		if current, err := readTokenFile(path); err == nil {
			store = current
			return nil
		}
		data, err := LoadFromKeyring()
		if err != nil {
			return err
		}
		store, err = unmarshalToken(data)
		if err != nil {
			return err
		}
		return store.saveLocked(path)
	})
	if err != nil {
		return nil, fmt.Errorf("migrate token from keyring: %w", err)
	}
	return store, nil
}

// readTokenFile reads without migration so it can also run under the writer lock.
func readTokenFile(path string) (*TokenStore, error) {
	data, _, err := decryptTokenFile(path)
	if err != nil {
		return nil, err
	}
	return unmarshalToken(data)
}

// ReplaceIfCurrent saves updated only if the stored credentials still match t.
// It returns the token that won the update, which may be a newer login.
func (t *TokenStore) ReplaceIfCurrent(path string, updated *TokenStore) (*TokenStore, error) {
	var active *TokenStore
	err := withTokenFileLock(path, func() error {
		current, err := readTokenFile(path)
		if err != nil {
			return err
		}
		active = current
		if !t.sameCredentials(current) {
			return nil
		}
		active = updated
		return updated.saveLocked(path)
	})
	if err != nil {
		return nil, err
	}
	return active, nil
}

func (t *TokenStore) sameCredentials(other *TokenStore) bool {
	return t.AccessToken == other.AccessToken && t.RefreshToken == other.RefreshToken &&
		t.ClientID == other.ClientID && t.ExpiresAt.Equal(other.ExpiresAt)
}

// unmarshalToken deserializes a TokenStore from JSON bytes.
func unmarshalToken(data []byte) (*TokenStore, error) {
	var store TokenStore
	if err := json.Unmarshal(data, &store); err != nil {
		return nil, fmt.Errorf("unmarshal token: %w", err)
	}
	return &store, nil
}

// DeleteToken removes the token file.
func DeleteToken(path string) error {
	return withTokenFileLock(path, func() error {
		if err := removeFileIfExists(path); err != nil {
			return fmt.Errorf("delete token file: %w", err)
		}
		_ = deleteLegacyToken()
		return nil
	})
}

// IsExpired checks whether the access token needs to be refreshed.
// Returns true if the token has expired or is within the expiry buffer.
func (t *TokenStore) IsExpired() bool {
	return time.Now().After(t.ExpiresAt.Add(-tokenExpiryBuffer))
}

// EnsureValid loads the stored token, refreshes it if expired, and returns
// a valid access token. This is intended for use in cobra PreRun hooks.
func EnsureValid(clientID, path string) (string, error) {
	store, err := EnsureValidStoreWithBaseURL(defaultOAuthBaseURL, clientID, path)
	if err != nil {
		return "", err
	}
	return store.AccessToken, nil
}

// EnsureValidStore loads the stored token, refreshes it if expired, persists
// the refreshed token, and returns the usable token store.
func EnsureValidStore(clientID, path string) (*TokenStore, error) {
	return EnsureValidStoreWithBaseURL(defaultOAuthBaseURL, clientID, path)
}

// EnsureValidWithBaseURL loads a valid access token using a specific OAuth
// base URL for refresh requests.
func EnsureValidWithBaseURL(baseURL, clientID, path string) (string, error) {
	store, err := EnsureValidStoreWithBaseURL(baseURL, clientID, path)
	if err != nil {
		return "", err
	}
	return store.AccessToken, nil
}

// EnsureValidStoreWithBaseURL loads the stored token and refreshes it against
// a specific OAuth base URL when expired.
func EnsureValidStoreWithBaseURL(baseURL, clientID, path string) (*TokenStore, error) {
	store, err := LoadToken(path)
	if err != nil {
		return nil, fmt.Errorf("no stored token: %w", err)
	}
	if !store.IsExpired() {
		return store, nil
	}
	return RefreshStoredTokenWithBaseURL(baseURL, resolveClientID(clientID, store), path, store)
}

// RefreshStoredToken refreshes a loaded token store and persists the new token.
func RefreshStoredToken(clientID, path string, store *TokenStore) (*TokenStore, error) {
	return RefreshStoredTokenWithBaseURL(defaultOAuthBaseURL, clientID, path, store)
}

// RefreshStoredTokenWithBaseURL refreshes a loaded token store using a
// specific OAuth base URL and persists the new token.
func RefreshStoredTokenWithBaseURL(
	baseURL, clientID, path string, store *TokenStore,
) (*TokenStore, error) {
	if len(store.RefreshToken) == 0 {
		return nil, errors.New(missingRefreshTokenMessage)
	}
	resp, err := RefreshAccessTokenWithBaseURL(baseURL, clientID, store.RefreshToken)
	if err != nil {
		if current, loadErr := readTokenFile(path); loadErr == nil && !store.sameCredentials(current) && !current.IsExpired() {
			return current, nil
		}
		return nil, fmt.Errorf("refresh token: %w", err)
	}
	if len(resp.RefreshToken) == 0 {
		resp.RefreshToken = store.RefreshToken
	}
	updated := buildUpdatedStore(resp, store, clientID)
	current, err := store.ReplaceIfCurrent(path, updated)
	if err != nil {
		return nil, fmt.Errorf("save refreshed token: %w", err)
	}
	if current != updated && current.IsExpired() {
		return nil, errors.New("stored token changed during refresh and is expired")
	}
	return current, nil
}

func resolveClientID(clientID string, store *TokenStore) string {
	if len(clientID) > 0 {
		return clientID
	}
	return store.ClientID
}

// buildUpdatedStore creates a new TokenStore from a refresh response.
func buildUpdatedStore(resp *TokenResponse, previous *TokenStore, clientID string) *TokenStore {
	updated := newTokenStore(resp, previous.ClientName, clientID, previous.LoggedInAt)
	if len(updated.Scope) == 0 {
		updated.Scope = previous.Scope
		updated.ScopeReported = previous.ScopeReported
	}
	updated.EnrichMetadata()
	if accountInfoEmpty(updated.Account) {
		updated.Account = previous.Account
	}
	if len(updated.QuotePermissions) == 0 {
		updated.QuotePermissions = previous.QuotePermissions
	}
	if previous.Permissions.TradeChecked {
		updated.Permissions.Trade = previous.Permissions.Trade
		updated.Permissions.TradeChecked = true
	}
	return updated
}

// removeFileIfExists removes a file, returning nil if it does not exist.
func removeFileIfExists(path string) error {
	err := os.Remove(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
