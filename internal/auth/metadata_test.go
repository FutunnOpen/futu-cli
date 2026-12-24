package auth

import (
	"encoding/base64"
	"slices"
	"testing"
	"time"
)

func TestTokenStoreEnrichMetadataFromJWT(t *testing.T) {
	payload := `{"iat":1700000000,"exp":1700003600,"account":{"member_id":"m-1","account_id":"id-1","account_no":"a-1","name":"Ada"},"quote_permissions":["HK","US"]}`
	token := "header." + base64.RawURLEncoding.EncodeToString([]byte(payload)) + ".signature"
	store := &TokenStore{AccessToken: token, Scope: "quote:read trade:read"}

	store.EnrichMetadata()

	if store.LoggedInAt.Unix() != 1700000000 {
		t.Fatalf("LoggedInAt = %v", store.LoggedInAt)
	}
	if store.ExpiresAt.Unix() != 1700003600 {
		t.Fatalf("ExpiresAt = %v", store.ExpiresAt)
	}
	if store.Account.MemberID != "m-1" || store.Account.AccountNo != "a-1" {
		t.Fatalf("Account = %#v", store.Account)
	}
	if store.Account.AccountID != "id-1" {
		t.Fatalf("AccountID = %q", store.Account.AccountID)
	}
	if !store.Permissions.Quote || !store.Permissions.Trade {
		t.Fatalf("Permissions = %#v", store.Permissions)
	}
	wantPermissions := []string{"HK", "US", "quote:read"}
	if len(store.QuotePermissions) != len(wantPermissions) {
		t.Fatalf("QuotePermissions = %#v", store.QuotePermissions)
	}
	for index, want := range wantPermissions {
		if store.QuotePermissions[index] != want {
			t.Fatalf("QuotePermissions[%d] = %q, want %q", index, store.QuotePermissions[index], want)
		}
	}
}

func TestNewTokenStoreRecordsLoginTime(t *testing.T) {
	before := time.Now()
	store := NewTokenStore(&TokenResponse{ExpiresIn: 3600}, "client", "id", time.Time{})
	if store.LoggedInAt.Before(before) || store.LoggedInAt.After(time.Now()) {
		t.Fatalf("LoggedInAt = %v", store.LoggedInAt)
	}
}

func TestNewTokenStoreUsesTopLevelAccountMetadata(t *testing.T) {
	response := &TokenResponse{
		ExpiresIn: 3600, MemberID: "member-1", AccountNo: "account-1",
		AccountType: "cash", AccountChannel: "futu", Name: "Ada",
		QuotePermissions: []string{"HK"},
	}
	store := NewTokenStore(response, "client", "id", time.Now())
	if store.Account.MemberID != "member-1" || store.Account.AccountNo != "account-1" {
		t.Fatalf("Account = %#v", store.Account)
	}
	if len(store.QuotePermissions) != 3 {
		t.Fatalf("QuotePermissions = %#v", store.QuotePermissions)
	}
}

func TestOpaqueTokenUsesScopePermissions(t *testing.T) {
	store := &TokenStore{AccessToken: "opaque-token", Scope: "quote:read trade:read"}
	store.EnrichMetadata()
	if !store.Permissions.Quote || !store.Permissions.Trade {
		t.Fatalf("Permissions = %#v", store.Permissions)
	}
}

func TestTradeScopesUseRecordedGrant(t *testing.T) {
	payload := `{"scope":"quote:read trade:read"}`
	jwt := "header." + base64.RawURLEncoding.EncodeToString([]byte(payload)) + ".signature"
	tests := []struct {
		name  string
		store *TokenStore
		want  []string
		known bool
	}{
		{"missing scope", NewTokenStore(&TokenResponse{}, "", "", time.Time{}), nil, false},
		{"legacy default", &TokenStore{Scope: defaultScopes}, nil, false},
		{"legacy write only", &TokenStore{Scope: "trade:write"}, []string{"trade:write"}, true},
		{"no trade grant", &TokenStore{Scope: "quote:read accid:*"}, nil, true},
		{"explicit default", NewTokenStore(&TokenResponse{Scope: defaultScopes}, "", "", time.Time{}),
			[]string{"trade:read", "trade:write"}, true},
		{"JWT overrides stored scope", &TokenStore{AccessToken: jwt, Scope: defaultScopes},
			[]string{"trade:read"}, true},
		{"deduplicated and sorted", &TokenStore{Scope: "trade:write trade:read trade:write"},
			[]string{"trade:read", "trade:write"}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.store.EnrichMetadata()
			got, known := tt.store.TradeScopes()
			if known != tt.known || !slices.Equal(got, tt.want) {
				t.Fatalf("TradeScopes() = %v, %t; want %v, %t", got, known, tt.want, tt.known)
			}
		})
	}
}

func TestTradeScopesAfterRefresh(t *testing.T) {
	previous := NewTokenStore(&TokenResponse{Scope: defaultScopes}, "", "", time.Time{})
	inherited := buildUpdatedStore(&TokenResponse{}, previous, "")
	assertTradeScopes(t, inherited, []string{"trade:read", "trade:write"})
	narrowed := buildUpdatedStore(&TokenResponse{Scope: "quote:read trade:read"}, previous, "")
	assertTradeScopes(t, narrowed, []string{"trade:read"})
	unknown := buildUpdatedStore(&TokenResponse{}, &TokenStore{Scope: defaultScopes}, "")
	if scopes, known := unknown.TradeScopes(); known {
		t.Fatalf("refresh promoted an ambiguous legacy scope: %v", scopes)
	}
}

func assertTradeScopes(t *testing.T, store *TokenStore, want []string) {
	t.Helper()
	got, known := store.TradeScopes()
	if !known || !slices.Equal(got, want) {
		t.Fatalf("TradeScopes() = %v, %t; want %v, true", got, known, want)
	}
}
