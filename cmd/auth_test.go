package cmd

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/futunn/futu/internal/auth"
	"github.com/futunn/futu/internal/config"
	"github.com/zalando/go-keyring"
)

func TestEnsureClientIDReusesStoredRegistration(t *testing.T) {
	previousConfig := cfg
	cfg = &config.Config{
		APIBase:           "https://webapi.futunn.com",
		ClientID:          "stored-client-id",
		ClientIDAPIBase:   "webapi.futunn.com",
		ClientIDOAuthBase: "https://webapi.futunn.com",
		RedirectURI:       "http://127.0.0.1:18888/callback",
	}
	t.Cleanup(func() { cfg = previousConfig })

	clientID, err := ensureClientID([]string{cfg.RedirectURI})
	if err != nil {
		t.Fatalf("ensureClientID() error = %v", err)
	}
	if clientID != cfg.ClientID {
		t.Fatalf("client ID = %q, want %q", clientID, cfg.ClientID)
	}
}

func TestEnsureClientIDRegistersWhenAPIBaseHostChanges(t *testing.T) {
	previousConfig := cfg
	previousRegister := registerOAuthClient
	t.Setenv("HOME", t.TempDir())
	cfg = &config.Config{
		APIBase:         "https://alt-webapi.example.test",
		ClientID:        "old-client-id",
		ClientIDAPIBase: "webapi.futunn.com",
		RedirectURI:     "http://127.0.0.1:18888/callback",
		TokenFile:       t.TempDir() + "/token.json",
	}
	registerOAuthClient = func(baseURL, _ string, redirectURIs []string) (*auth.RegistrationResponse, error) {
		if baseURL != "https://alt-webapi.example.test" {
			t.Fatalf("baseURL = %q, want https://alt-webapi.example.test", baseURL)
		}
		if len(redirectURIs) != 1 || redirectURIs[0] != cfg.RedirectURI {
			t.Fatalf("redirect URIs = %#v", redirectURIs)
		}
		return &auth.RegistrationResponse{ClientID: "new-client-id"}, nil
	}
	t.Cleanup(func() {
		cfg = previousConfig
		registerOAuthClient = previousRegister
	})

	clientID, err := ensureClientID([]string{cfg.RedirectURI})
	if err != nil {
		t.Fatalf("ensureClientID() error = %v", err)
	}
	if clientID != "new-client-id" || cfg.ClientID != "new-client-id" {
		t.Fatalf("client ID = %q, config = %q; want new-client-id", clientID, cfg.ClientID)
	}
	if cfg.ClientIDAPIBase != "alt-webapi.example.test" {
		t.Fatalf("client_id_api_base = %q", cfg.ClientIDAPIBase)
	}
	if cfg.ClientIDOAuthBase != "https://alt-webapi.example.test" {
		t.Fatalf("client_id_oauth_base = %q", cfg.ClientIDOAuthBase)
	}
}

func TestEnsureClientIDRegistersWhenAPIBaseHostIsMissing(t *testing.T) {
	previousConfig := cfg
	previousRegister := registerOAuthClient
	t.Setenv("HOME", t.TempDir())
	cfg = &config.Config{
		APIBase:     "https://webapi.futunn.com",
		ClientID:    "old-client-id",
		RedirectURI: "http://127.0.0.1:18888/callback",
		TokenFile:   t.TempDir() + "/token.json",
	}
	registerOAuthClient = func(baseURL, _ string, redirectURIs []string) (*auth.RegistrationResponse, error) {
		if baseURL != "https://webapi.futunn.com" {
			t.Fatalf("baseURL = %q, want https://webapi.futunn.com", baseURL)
		}
		if len(redirectURIs) != 1 || redirectURIs[0] != cfg.RedirectURI {
			t.Fatalf("redirect URIs = %#v", redirectURIs)
		}
		return &auth.RegistrationResponse{ClientID: "new-client-id"}, nil
	}
	t.Cleanup(func() {
		cfg = previousConfig
		registerOAuthClient = previousRegister
	})

	clientID, err := ensureClientID([]string{cfg.RedirectURI})
	if err != nil {
		t.Fatalf("ensureClientID() error = %v", err)
	}
	if clientID != "new-client-id" || cfg.ClientID != "new-client-id" {
		t.Fatalf("client ID = %q, config = %q; want new-client-id", clientID, cfg.ClientID)
	}
	if cfg.ClientIDAPIBase != "webapi.futunn.com" {
		t.Fatalf("client_id_api_base = %q", cfg.ClientIDAPIBase)
	}
	if cfg.ClientIDOAuthBase != "https://webapi.futunn.com" {
		t.Fatalf("client_id_oauth_base = %q", cfg.ClientIDOAuthBase)
	}
}

func TestEnsureClientIDRegistersWhenOAuthBaseBindingIsMissing(t *testing.T) {
	previousConfig := cfg
	previousRegister := registerOAuthClient
	t.Setenv("HOME", t.TempDir())
	cfg = &config.Config{
		APIBase:         "https://alt-webapi.example.test",
		ClientID:        "old-client-id",
		ClientIDAPIBase: "alt-webapi.example.test",
		RedirectURI:     "http://127.0.0.1:18888/callback",
		TokenFile:       t.TempDir() + "/token.json",
	}
	registerOAuthClient = func(baseURL, _ string, redirectURIs []string) (*auth.RegistrationResponse, error) {
		if baseURL != "https://alt-webapi.example.test" {
			t.Fatalf("baseURL = %q, want https://alt-webapi.example.test", baseURL)
		}
		if len(redirectURIs) != 1 || redirectURIs[0] != cfg.RedirectURI {
			t.Fatalf("redirect URIs = %#v", redirectURIs)
		}
		return &auth.RegistrationResponse{ClientID: "new-client-id"}, nil
	}
	t.Cleanup(func() {
		cfg = previousConfig
		registerOAuthClient = previousRegister
	})

	clientID, err := ensureClientID([]string{cfg.RedirectURI})
	if err != nil {
		t.Fatalf("ensureClientID() error = %v", err)
	}
	if clientID != "new-client-id" || cfg.ClientID != "new-client-id" {
		t.Fatalf("client ID = %q, config = %q; want new-client-id", clientID, cfg.ClientID)
	}
	if cfg.ClientIDOAuthBase != "https://alt-webapi.example.test" {
		t.Fatalf("client_id_oauth_base = %q", cfg.ClientIDOAuthBase)
	}
}

func TestAPIBaseHostNormalizesSchemePortAndPath(t *testing.T) {
	got, err := apiBaseHost("https://WebAPI.Futunn.com:443/api/v1.0")
	if err != nil {
		t.Fatalf("apiBaseHost() error = %v", err)
	}
	if got != "webapi.futunn.com" {
		t.Fatalf("host = %q, want webapi.futunn.com", got)
	}
}

func TestAuthorizationURLUsesConfiguredAPIBase(t *testing.T) {
	previousConfig := cfg
	cfg = &config.Config{APIBase: "https://alt-webapi.example.test/api/v1.0"}
	t.Cleanup(func() { cfg = previousConfig })

	request := &authorizationRequest{
		ClientID:    "cid-001",
		RedirectURI: "http://127.0.0.1:18888/callback",
		State:       "state-abc",
		PKCE:        &auth.PKCEParams{CodeChallenge: "challenge123", Method: "S256"},
	}
	if err := assignAuthorizationURL(request, false); err != nil {
		t.Fatalf("assignAuthorizationURL() error = %v", err)
	}
	if !strings.HasPrefix(request.URL, "https://alt-webapi.example.test/oauth2/authorize/confirm?") {
		t.Fatalf("authorization URL = %q", request.URL)
	}
	if strings.Contains(request.URL, "prompt=") {
		t.Fatal("reuse mode fallback must not force fresh consent")
	}
}

func TestLoginReuseTokenSkipsAuthorization(t *testing.T) {
	path, previous := loginHandoffFixture(t)
	if err := loginWith(path, true, func(string, bool) error {
		t.Fatal("login --reuse-token should reuse the existing valid token")
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	assertStoredGrant(t, path, previous.AccessToken, previous.Scope)
}

func TestDefaultLoginReauthorizesAndReplacesOnlyAfterSuccess(t *testing.T) {
	path, previous := loginHandoffFixture(t)
	err := loginWith(path, false, func(target string, reauthorize bool) error {
		if !reauthorize || target != path {
			t.Fatal("reauthorization was not started for the current token file")
		}
		assertStoredGrant(t, path, previous.AccessToken, previous.Scope)
		return exchangeAndSave(&auth.CallbackResult{Error: "access_denied"}, nil, path)
	})
	if err == nil {
		t.Fatal("expected a declined authorization to fail")
	}
	assertStoredGrant(t, path, previous.AccessToken, previous.Scope)

	if err := saveLoginToken(&auth.TokenResponse{}, previous.ClientID, path); err == nil {
		t.Fatal("expected an unusable token response to fail")
	}
	assertStoredGrant(t, path, previous.AccessToken, previous.Scope)

	const newAccessToken, newScope = "new-access", "trade:read"
	response := &auth.TokenResponse{
		AccessToken: newAccessToken, Scope: newScope, ExpiresIn: int(time.Hour.Seconds()),
		Account: previous.Account,
	}
	if err := saveLoginToken(response, previous.ClientID, path); err != nil {
		t.Fatalf("replace token: %v", err)
	}
	assertStoredGrant(t, path, newAccessToken, newScope)
}

func loginHandoffFixture(t *testing.T) (string, *auth.TokenStore) {
	t.Helper()
	keyring.MockInit()
	previousConfig := cfg
	t.Cleanup(func() { cfg = previousConfig })
	cfg = &config.Config{
		APIBase: "https://webapi.futunn.com", ClientID: "existing-client",
		ClientIDAPIBase: "webapi.futunn.com", ClientIDOAuthBase: "https://webapi.futunn.com",
	}
	path := t.TempDir() + "/token.enc"
	store := &auth.TokenStore{
		AccessToken: "previous-access", RefreshToken: "previous-refresh",
		ClientID: cfg.ClientID, ExpiresAt: time.Now().Add(time.Hour), Scope: "trade:read trade:write",
		Account: auth.AccountInfo{AccountID: "account", AccountType: "cash"},
	}
	if err := store.Save(path); err != nil {
		t.Fatalf("save old token: %v", err)
	}
	return path, store
}

func assertStoredGrant(t *testing.T, path, accessToken, scope string) {
	t.Helper()
	got, err := auth.LoadToken(path)
	if err != nil {
		t.Fatalf("load active token: %v", err)
	}
	if got.AccessToken != accessToken || got.Scope != scope {
		t.Fatalf("unexpected active token or scope: scope = %q, want %q", got.Scope, scope)
	}
}

func TestStatusRefreshClientIDUsesMatchingConfiguredClientID(t *testing.T) {
	previousConfig := cfg
	cfg = &config.Config{
		APIBase:           "https://webapi.futunn.com",
		ClientID:          "configured-client-id",
		ClientIDAPIBase:   "webapi.futunn.com",
		ClientIDOAuthBase: "https://webapi.futunn.com",
	}
	t.Cleanup(func() { cfg = previousConfig })

	clientID, err := statusRefreshClientID(&auth.TokenStore{ClientID: "stored-client-id"})
	if err != nil {
		t.Fatalf("statusRefreshClientID() error = %v", err)
	}
	if clientID != cfg.ClientID {
		t.Fatalf("client ID = %q, want %q", clientID, cfg.ClientID)
	}
}

func TestStatusRefreshClientIDRejectsUnboundStoredClientID(t *testing.T) {
	previousConfig := cfg
	cfg = &config.Config{APIBase: "https://webapi.futunn.com"}
	t.Cleanup(func() { cfg = previousConfig })

	_, err := statusRefreshClientID(&auth.TokenStore{ClientID: "stored-client-id"})
	if err == nil {
		t.Fatal("expected stored token client_id without matching api_base to be rejected")
	}
}

func TestNewAuthStatusValidToken(t *testing.T) {
	const configuredClientID = "configured-client-id"
	now := time.Now()
	store := &auth.TokenStore{
		LoggedInAt: now.Add(-time.Hour), ExpiresAt: now.Add(time.Hour),
		ClientName: "test-client",
		Account: auth.AccountInfo{
			FutuID:      "futu-1",
			MemberID:    "member-1",
			AccountNo:   "account-1",
			AccountID:   "account-id-1",
			AccountType: "margin",
		},
		QuotePermissions: []string{"HK", "US"},
	}
	status := newAuthStatus(store, configuredClientID)
	if status.Token.Status != statusLoggedIn {
		t.Fatalf("status = %q", status.Token.Status)
	}
	if status.Token.ClientID != configuredClientID {
		t.Fatalf("client ID = %q, want %q", status.Token.ClientID, configuredClientID)
	}
	if status.Token.LoggedInAt == nil || status.Token.ExpiresAt == nil {
		t.Fatal("expected login and expiry timestamps")
	}
	if status.Account == nil {
		t.Fatalf("account = %#v", status.Account)
	}
	if status.Account.AccountID != "account-id-1" || status.Account.AccountType != "margin" {
		t.Fatalf("non-sensitive account fields were not preserved: %#v", status.Account)
	}
	if status.Account.FutuID != "" || status.Account.MemberID != "" || status.Account.AccountNo != "" {
		t.Fatalf("sensitive user IDs must not be exposed: %#v", status.Account)
	}
	if len(status.QuotePermissions) != 2 {
		t.Fatalf("quote permissions = %#v", status.QuotePermissions)
	}
}

func TestNewAuthStatusOmitsAccountWithOnlyUserIdentifiers(t *testing.T) {
	store := &auth.TokenStore{
		ExpiresAt: time.Now().Add(time.Hour),
		Account: auth.AccountInfo{
			FutuID:    "futu-1",
			MemberID:  "member-1",
			AccountNo: "account-1",
		},
	}
	status := newAuthStatus(store, "")
	if status.Account != nil {
		t.Fatalf("account with only sensitive user IDs must be omitted: %#v", status.Account)
	}
}

func TestNewAuthStatusExpiredToken(t *testing.T) {
	store := &auth.TokenStore{ExpiresAt: time.Now().Add(-time.Minute)}
	status := newAuthStatus(store, "")
	if status.Token.Status != statusExpired {
		t.Fatalf("status = %q", status.Token.Status)
	}
}

func TestNewAuthStatusWithoutToken(t *testing.T) {
	const configuredClientID = "configured-client-id"
	status := newAuthStatus(nil, configuredClientID)
	if status.Token.Status != statusNotLoggedIn {
		t.Fatalf("status = %q", status.Token.Status)
	}
	if status.Token.LoggedInAt != nil || status.Token.ExpiresAt != nil {
		t.Fatal("timestamps must be nil without a token")
	}
	if status.Token.ClientID != configuredClientID || status.TradePermissions != nil {
		t.Fatalf("status without token = %#v", status)
	}
}

func TestRunStatusShowsClientIDAndTradeScopes(t *testing.T) {
	const storedClientID = "stored-client-id"
	const accessToken = "test-access-token"
	const refreshToken = "test-refresh-token"
	previousConfig, previousTokenFile, previousFormat := cfg, tokenFile, outputFormat
	t.Cleanup(func() { cfg, tokenFile, outputFormat = previousConfig, previousTokenFile, previousFormat })
	tokenFile = t.TempDir() + "/token.enc"
	cfg = &config.Config{ClientID: "different-configured-client-id"}
	store := &auth.TokenStore{
		AccessToken: accessToken, RefreshToken: refreshToken, ExpiresAt: time.Now().Add(time.Hour),
		ClientID: storedClientID, Scope: "quote:read trade:read accid:*",
	}
	if err := store.Save(tokenFile); err != nil {
		t.Fatalf("save token: %v", err)
	}

	for _, format := range []string{formatJSON, formatTable} {
		t.Run(format, func(t *testing.T) {
			outputFormat = format
			got := captureStdout(t, func() {
				if err := runStatus(nil, nil); err != nil {
					t.Fatalf("runStatus() error = %v", err)
				}
			})
			if strings.Contains(got, accessToken) || strings.Contains(got, refreshToken) {
				t.Fatal("auth status exposed a token")
			}
			if format == formatJSON {
				assertAuthStatusJSON(t, got, storedClientID)
			} else if !strings.Contains(got, "Client ID") || !strings.Contains(got, storedClientID) ||
				!strings.Contains(got, "Trade Permissions") || !strings.Contains(got, "trade:read") ||
				strings.Contains(got, "trade:write") {
				t.Fatalf("table did not show client ID and read-only scope:\n%s", got)
			}
		})
	}
}

func assertAuthStatusJSON(t *testing.T, data, clientID string) {
	t.Helper()
	var got struct {
		Token struct {
			ClientID string `json:"client_id"`
		} `json:"token"`
		TradePermissions []string `json:"trade_permissions"`
		QuotePermissions []string `json:"quote_permissions"`
		Permissions      struct {
			Trade bool `json:"trade"`
		} `json:"permissions"`
	}
	if err := json.Unmarshal([]byte(data), &got); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	if got.Token.ClientID != clientID || !got.Permissions.Trade ||
		!slices.Equal(got.TradePermissions, []string{"trade:read"}) ||
		!slices.Equal(got.QuotePermissions, []string{"quote:read"}) {
		t.Fatalf("auth status = %s", data)
	}
}

func TestAuthStatusDistinguishesUnknownAndEmptyTradeScopes(t *testing.T) {
	previousFormat := outputFormat
	t.Cleanup(func() { outputFormat = previousFormat })
	outputFormat = formatJSON
	tests := []struct{ scope, label, wantJSON string }{
		{"", "unknown", ""},
		{"quote:read", "none", "[]"},
	}
	for _, tt := range tests {
		store := &auth.TokenStore{Scope: tt.scope, ExpiresAt: time.Now().Add(time.Hour)}
		store.EnrichMetadata()
		status := newAuthStatus(store, "")
		if got := formatTradePermissions(status.TradePermissions); got != tt.label {
			t.Errorf("trade permissions for %q = %q, want %q", tt.scope, got, tt.label)
		}
		text := captureStdout(t, func() {
			if err := printAuthStatus(status); err != nil {
				t.Fatalf("print status: %v", err)
			}
		})
		var data map[string]json.RawMessage
		if err := json.Unmarshal([]byte(text), &data); err != nil {
			t.Fatalf("decode status: %v", err)
		}
		if got := string(data["trade_permissions"]); got != tt.wantJSON {
			t.Errorf("trade permissions JSON for %q = %q, want %q", tt.scope, got, tt.wantJSON)
		}
	}
}

func TestRunLogoutDeletesLocalToken(t *testing.T) {
	keyring.MockInit()
	previousTokenFile := tokenFile
	t.Cleanup(func() {
		tokenFile = previousTokenFile
	})

	path := t.TempDir() + "/token.json"
	store := &auth.TokenStore{
		AccessToken: "access-token",
		ClientID:    "stored-client-id",
	}
	if err := store.Save(path); err != nil {
		t.Fatalf("save token: %v", err)
	}

	tokenFile = path
	if err := runLogout(nil, nil); err != nil {
		t.Fatalf("runLogout() error = %v", err)
	}
	if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
		t.Fatalf("local token still exists after revoke failure: %v", statErr)
	}
}
