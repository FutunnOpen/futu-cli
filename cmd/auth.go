package cmd

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/futunn/futu/internal/auth"
	"github.com/futunn/futu/internal/client"
	"github.com/futunn/futu/internal/config"
	apierr "github.com/futunn/futu/internal/errors"
	"github.com/futunn/futu/internal/output"
	"github.com/futunn/futu/internal/service"
)

const (
	statusLoggedIn    = "logged in"
	statusExpired     = "expired"
	statusNotLoggedIn = "not logged in"
	statusNA          = "N/A"
	statusHeaderKey   = "Key"
	statusHeaderValue = "Value"
	labelStatus       = "Status"
	labelExpires      = "Expires"
	labelClientName   = "Client Name"
	labelClientID     = "Client ID"
	labelLoggedInAt   = "Logged In At"
	labelQuoteAccess  = "Quote Access"
	labelTradeAccess  = "Trade Access"
	labelAccountID    = "Account ID"
	labelAccountType  = "Account Type"
	labelAccountChan  = "Account Channel"
	labelAccountName  = "Account Name"
	labelActivePkgs   = "Activated Packages"
	labelInactivePkgs = "Unactivated Packages"
	labelQuotePerms   = "Quote Permissions"
	labelTradePerms   = "Trade Permissions"
	messageUsingToken = "Already signed in. Reusing the existing token."
	messageRefreshed  = "Token refreshed."
	messageLoginOK    = "Login successful."
)

const (
	statusScopeUnknown = "unknown"
	statusScopeNone    = "none"
	tradeScopesJSONKey = "trade_permissions"
)

const authorizationTimeout = 30 * time.Minute

var (
	clientNameFlag string
	noBrowserFlag  bool
	reuseTokenFlag bool
)

var registerOAuthClient = auth.RegisterClientWithBaseURL

var authCmd = &cobra.Command{Use: "auth", Short: "Manage OAuth2 authentication"}
var loginCmd = &cobra.Command{
	Use:   "login",
	Short: "Start a new OAuth2 authorization",
	Long:  "Start a new OAuth2 authorization, keeping the current token until the new login succeeds.",
	RunE:  runLogin,
}
var logoutCmd = &cobra.Command{
	Use:   "logout",
	Short: "Clear the stored OAuth token",
	Long:  "Clear the stored OAuth token. The next authenticated command will require sign-in again.",
	Args:  cobra.NoArgs,
	RunE:  runLogout,
}
var statusCmd = &cobra.Command{
	Use: "status", Short: "Show local OAuth client, token, account, and permission status", RunE: runStatus,
}
var registerCmd = &cobra.Command{Use: "register", Short: "Re-register the OAuth2 client", RunE: runRegister}

func init() {
	loginCmd.Flags().StringVar(&clientNameFlag, "client-name", "", "Client name used to identify the AI agent (default: user@host)")
	loginCmd.Flags().BoolVar(&noBrowserFlag, "no-browser", false, "Do not open a browser automatically (default: false)")
	loginCmd.Flags().BoolVar(&reuseTokenFlag, "reuse-token", false, "Reuse or refresh the existing token if possible before starting a new authorization")
	authCmd.AddCommand(loginCmd, logoutCmd, statusCmd, registerCmd)
	rootCmd.AddCommand(authCmd)
}

func runLogin(_ *cobra.Command, _ []string) error {
	if cfg == nil {
		return fmt.Errorf("configuration not loaded; please check your config file")
	}
	return loginWith(effectiveTokenFile(), reuseTokenFlag, startLocalLogin)
}

func loginWith(path string, reuseToken bool, authorize func(string, bool) error) error {
	if reuseToken && useExistingToken(path) {
		return nil
	}
	return authorize(path, !reuseToken)
}

func useExistingToken(path string) bool {
	if !clientIDMatchesCurrentAPIBase() {
		return false
	}
	store, err := auth.LoadToken(path)
	if err != nil {
		return false
	}
	if !store.IsExpired() {
		syncStoredAccount(path, store)
		fmt.Fprintln(os.Stderr, messageUsingToken)
		return true
	}
	clientID := cfg.ClientID
	if len(clientID) == 0 {
		clientID = store.ClientID
	}
	oauthBaseURL, err := currentOAuthBaseURL()
	if err != nil {
		return false
	}
	if _, err := auth.EnsureValidWithBaseURL(oauthBaseURL, clientID, path); err != nil {
		fmt.Fprintf(os.Stderr, "Existing token refresh failed; starting a new authorization: %v\n", err)
		return false
	}
	if refreshed, err := auth.LoadToken(path); err == nil {
		syncStoredAccount(path, refreshed)
	}
	fmt.Fprintln(os.Stderr, messageRefreshed)
	return true
}

func startLocalLogin(path string, reauthorize bool) error {
	server, err := newLoginCallbackServer()
	if err != nil {
		return fmt.Errorf("start callback server: %w", err)
	}
	defer server.Shutdown()
	redirectURI := server.RedirectURI()
	clientID, err := ensureClientID([]string{redirectURI})
	if err != nil {
		return err
	}
	request, err := newAuthorizationRequest(clientID, redirectURI)
	if err != nil {
		return err
	}
	if err := assignAuthorizationURL(request, reauthorize); err != nil {
		return err
	}
	if err := presentAuthorizationURL(request.URL); err != nil {
		return err
	}
	result, err := waitForCallback(server, redirectURI)
	if err != nil {
		return err
	}
	return exchangeAndSave(result, request, path)
}

func newLoginCallbackServer() (*auth.CallbackServer, error) {
	if len(cfg.ClientID) > 0 && len(cfg.RedirectURI) > 0 {
		return auth.NewCallbackServerForRedirectURI(cfg.RedirectURI)
	}
	return auth.NewCallbackServer()
}

type authorizationRequest struct {
	ClientID    string
	RedirectURI string
	State       string
	PKCE        *auth.PKCEParams
	URL         string
}

func newAuthorizationRequest(clientID, redirectURI string) (*authorizationRequest, error) {
	pkce, err := auth.GeneratePKCE()
	if err != nil {
		return nil, fmt.Errorf("generate PKCE: %w", err)
	}
	state, err := auth.GenerateState()
	if err != nil {
		return nil, fmt.Errorf("generate state: %w", err)
	}
	return &authorizationRequest{
		ClientID: clientID, RedirectURI: redirectURI, State: state, PKCE: pkce,
		URL: "",
	}, nil
}

func assignAuthorizationURL(request *authorizationRequest, reauthorize bool) error {
	oauthBaseURL, err := currentOAuthBaseURL()
	if err != nil {
		return err
	}
	request.URL, err = auth.BuildAuthorizationURLWithBaseURL(
		oauthBaseURL, request.ClientID, request.RedirectURI, request.PKCE, request.State, reauthorize,
	)
	if err != nil {
		return fmt.Errorf("build authorization URL: %w", err)
	}
	return nil
}

func presentAuthorizationURL(authURL string) error {
	fmt.Fprintf(os.Stderr, "Complete authorization in your browser:\n%s\n", authURL)
	if noBrowserFlag {
		return nil
	}
	if err := openBrowser(authURL); err != nil {
		fmt.Fprintf(os.Stderr, "Could not open the browser automatically. Open the URL above manually: %v\n", err)
	}
	return nil
}

func waitForCallback(server *auth.CallbackServer, redirectURI string) (*auth.CallbackResult, error) {
	ctx, cancel := context.WithTimeout(context.Background(), authorizationTimeout)
	defer cancel()
	if !noBrowserFlag {
		return waitForHTTPCallback(ctx, server)
	}
	fmt.Fprintln(os.Stderr, "If the browser cannot connect to the local callback port, copy the full callback URL from the address bar and paste it here:")
	return waitForHTTPOrManualCallback(ctx, server, redirectURI)
}

type callbackOutcome struct {
	result *auth.CallbackResult
	err    error
}

func waitForHTTPCallback(ctx context.Context, server *auth.CallbackServer) (*auth.CallbackResult, error) {
	result, err := server.WaitForCallback(ctx)
	if err != nil {
		return nil, fmt.Errorf("waiting for authorization: %w", err)
	}
	return result, nil

}

func waitForHTTPOrManualCallback(
	ctx context.Context, server *auth.CallbackServer, redirectURI string,
) (*auth.CallbackResult, error) {
	outcomes := make(chan callbackOutcome, 2)
	go func() {
		result, err := server.WaitForCallback(ctx)
		outcomes <- callbackOutcome{result: result, err: err}
	}()
	go readManualCallback(redirectURI, outcomes)
	select {
	case outcome := <-outcomes:
		if outcome.err != nil {
			return nil, fmt.Errorf("waiting for authorization: %w", outcome.err)
		}
		return outcome.result, nil
	case <-ctx.Done():
		return nil, fmt.Errorf("waiting for authorization: %w", ctx.Err())
	}
}

func readManualCallback(redirectURI string, outcomes chan<- callbackOutcome) {
	reader := bufio.NewReader(os.Stdin)
	for {
		value, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		result, err := auth.ParseCallbackURL(strings.TrimSpace(value), redirectURI)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Invalid callback URL. Paste it again: %v\n", err)
			continue
		}
		outcomes <- callbackOutcome{result: result}
		return
	}
}

func exchangeAndSave(result *auth.CallbackResult, request *authorizationRequest, path string) error {
	if len(result.Error) > 0 {
		return fmt.Errorf("authorization failed: %s", result.Error)
	}
	if result.State != request.State {
		return fmt.Errorf("state validation failed; possible CSRF attack")
	}
	oauthBaseURL, err := currentOAuthBaseURL()
	if err != nil {
		return err
	}
	response, err := auth.ExchangeCodeWithBaseURL(oauthBaseURL, request.ClientID, result.Code, request.RedirectURI, request.PKCE.CodeVerifier)
	if err != nil {
		return fmt.Errorf("exchange code: %w", err)
	}
	return saveLoginToken(response, request.ClientID, path)
}

func ensureClientID(redirectURIs []string) (string, error) {
	if len(cfg.ClientID) > 0 && cfg.RedirectURI == redirectURIs[0] && clientIDMatchesCurrentAPIBase() {
		return cfg.ClientID, nil
	}
	return registerAndSaveClientID(redirectURIs)
}

func registerAndSaveClientID(redirectURIs []string) (string, error) {
	apiBaseHost, err := currentAPIBaseHost()
	if err != nil {
		return "", err
	}
	oauthBaseURL, err := currentOAuthBaseURL()
	if err != nil {
		return "", err
	}
	response, err := registerOAuthClient(oauthBaseURL, auth.BuildClientName(clientNameFlag), redirectURIs)
	if err != nil {
		return "", fmt.Errorf("client registration: %w", err)
	}
	if err := cfg.Set(config.KeyClientID, response.ClientID); err != nil {
		return "", fmt.Errorf("set client_id: %w", err)
	}
	if err := cfg.Set(config.KeyRedirectURI, redirectURIs[0]); err != nil {
		return "", fmt.Errorf("set redirect_uri: %w", err)
	}
	if err := cfg.Set(config.KeyClientIDAPIBase, apiBaseHost); err != nil {
		return "", fmt.Errorf("set client_id_api_base: %w", err)
	}
	if err := cfg.Set(config.KeyClientIDOAuthBase, oauthBaseURL); err != nil {
		return "", fmt.Errorf("set client_id_oauth_base: %w", err)
	}
	if err := cfg.Save(); err != nil {
		return "", fmt.Errorf("save config: %w", err)
	}
	return response.ClientID, nil
}

func clientIDMatchesCurrentAPIBase() bool {
	if cfg == nil || len(cfg.ClientID) == 0 || len(cfg.ClientIDAPIBase) == 0 || len(cfg.ClientIDOAuthBase) == 0 {
		return false
	}
	apiBaseHost, err := currentAPIBaseHost()
	if err != nil {
		return false
	}
	oauthBaseURL, err := currentOAuthBaseURL()
	if err != nil {
		return false
	}
	return strings.EqualFold(cfg.ClientIDAPIBase, apiBaseHost) &&
		strings.EqualFold(cfg.ClientIDOAuthBase, oauthBaseURL)
}

func currentAPIBaseHost() (string, error) {
	if cfg == nil {
		return "", fmt.Errorf("configuration not loaded; please check your config file")
	}
	return apiBaseHost(cfg.APIBase)
}

func currentOAuthBaseURL() (string, error) {
	if cfg == nil {
		return "", fmt.Errorf("configuration not loaded; please check your config file")
	}
	return auth.OAuthBaseOrigin(cfg.APIBase)
}

func apiBaseHost(value string) (string, error) {
	value = strings.TrimSpace(value)
	if len(value) == 0 {
		return "", fmt.Errorf("api_base cannot be empty")
	}
	parsed, err := url.Parse(value)
	if err != nil || len(parsed.Host) == 0 {
		parsed, err = url.Parse("https://" + value)
	}
	if err != nil {
		return "", fmt.Errorf("parse api_base: %w", err)
	}
	host := strings.ToLower(parsed.Hostname())
	if len(host) == 0 {
		return "", fmt.Errorf("api_base must include a host")
	}
	return host, nil
}

func clientIDAPIBaseMismatchError() error {
	currentHost, err := currentAPIBaseHost()
	if err != nil {
		return err
	}
	currentOAuthBase, err := currentOAuthBaseURL()
	if err != nil {
		return err
	}
	registeredHost := cfg.ClientIDAPIBase
	if len(registeredHost) == 0 {
		registeredHost = "unknown"
	}
	registeredOAuthBase := cfg.ClientIDOAuthBase
	if len(registeredOAuthBase) == 0 {
		registeredOAuthBase = "unknown"
	}
	return fmt.Errorf(
		"client_id is registered for api_base host %q and OAuth base %q, current api_base host is %q and OAuth base is %q\nRun 'futu auth login' to register a client_id for the current api_base",
		registeredHost,
		registeredOAuthBase,
		currentHost,
		currentOAuthBase,
	)
}

func runRegister(_ *cobra.Command, _ []string) error {
	server, err := auth.NewCallbackServer()
	if err != nil {
		return fmt.Errorf("start callback server: %w", err)
	}
	redirectURI := server.RedirectURI()
	server.Shutdown()
	_, err = registerAndSaveClientID([]string{redirectURI})
	return err
}

func saveLoginToken(response *auth.TokenResponse, clientID, path string) error {
	store := auth.NewTokenStore(response, auth.BuildClientName(clientNameFlag), clientID, time.Time{})
	if len(strings.TrimSpace(store.AccessToken)) == 0 || store.IsExpired() {
		return errors.New("authorization did not return a usable access token")
	}
	if err := store.Save(path); err != nil {
		return fmt.Errorf("save token: %w", err)
	}
	syncStoredAccount(path, store)
	fmt.Fprintln(os.Stderr, messageLoginOK)
	return nil
}

func syncStoredAccount(path string, store *auth.TokenStore) {
	previous := *store
	store.EnrichMetadata()
	if store.LoggedInAt.IsZero() {
		store.LoggedInAt = tokenFileModTime(path)
	}
	if !accountMetadataComplete(store.Account) {
		fillStoredAccount(store)
	}
	_, _ = previous.ReplaceIfCurrent(path, store)
}

func fillStoredAccount(store *auth.TokenStore) {
	source, _ := reportSourceHeaderValue()
	httpClient := client.New(
		cfg.APIBase,
		client.WithToken(store.AccessToken),
		client.WithClientName(auth.BuildClientName(clientNameFlag)),
		client.WithVersion(Version),
		client.WithReportSource(source),
	)
	accounts, err := service.NewTradeService(httpClient).ListAccounts(context.Background())
	if err != nil {
		markTradePermission(store, err)
		return
	}
	if account := selectStatusAccount(accounts); account != nil {
		mergeStatusAccount(&store.Account, account)
		store.Permissions.Trade = true
		store.Permissions.TradeChecked = true
	}
}

func accountMetadataComplete(account auth.AccountInfo) bool {
	return len(account.AccountID) > 0 && len(account.AccountType) > 0
}

func selectStatusAccount(accounts []service.Account) *service.Account {
	if len(accounts) == 0 {
		return nil
	}
	for index := range accounts {
		if accounts[index].AccountID == cfg.DefaultAcct || accounts[index].AccountNo == cfg.DefaultAcct {
			return &accounts[index]
		}
	}
	return &accounts[0]
}

func mergeStatusAccount(target *auth.AccountInfo, source *service.Account) {
	if len(target.FutuID) == 0 {
		target.FutuID = source.FutuID
	}
	if len(target.AccountNo) == 0 {
		target.AccountNo = source.AccountNo
	}
	if len(target.AccountID) == 0 {
		target.AccountID = source.AccountID
	}
	if len(target.MemberID) == 0 {
		target.MemberID = source.MemberID
	}
	if len(target.AccountType) == 0 {
		target.AccountType = source.Type
	}
	if len(target.AccountChannel) == 0 {
		target.AccountChannel = source.AccountChannel
		if len(target.AccountChannel) == 0 {
			target.AccountChannel = source.Channel
		}
		if len(target.AccountChannel) == 0 {
			target.AccountChannel = source.SecurityFirm
		}
	}
	if len(target.Name) == 0 {
		target.Name = source.Name
	}
}

func markTradePermission(store *auth.TokenStore, err error) {
	var cliErr *apierr.CLIError
	if errors.As(err, &cliErr) && cliErr.Code == apierr.CodePermission {
		store.Permissions.Trade = false
		store.Permissions.TradeChecked = true
	}
}

func runLogout(_ *cobra.Command, _ []string) error {
	path := effectiveTokenFile()
	if err := auth.DeleteToken(path); err != nil {
		return fmt.Errorf("logout: %w", err)
	}
	fmt.Fprintln(os.Stderr, "Logged out successfully.")
	return nil
}

func runStatus(_ *cobra.Command, _ []string) error {
	path := effectiveTokenFile()
	store, err := auth.LoadToken(path)
	if err != nil {
		if err := printAuthStatus(newAuthStatus(nil, configuredStatusClientID())); err != nil {
			return err
		}
		return fmt.Errorf("%s", statusNotLoggedIn)
	}
	store, err = refreshTokenIfExpired(path, store)
	if err != nil {
		return fmt.Errorf("refresh token: %w", err)
	}
	store.EnrichMetadata()
	if store.LoggedInAt.IsZero() {
		store.LoggedInAt = tokenFileModTime(path)
	}
	if len(store.Account.AccountID) == 0 {
		store.Account.AccountID = cfg.DefaultAcct
	}
	return printAuthStatus(newAuthStatus(store, configuredStatusClientID()))
}

func configuredStatusClientID() string {
	if cfg != nil {
		return cfg.ClientID
	}
	return ""
}

func refreshTokenIfExpired(path string, store *auth.TokenStore) (*auth.TokenStore, error) {
	if !store.IsExpired() {
		return store, nil
	}
	clientID, err := statusRefreshClientID(store)
	if err != nil {
		return nil, err
	}
	oauthBaseURL, err := currentOAuthBaseURL()
	if err != nil {
		return nil, err
	}
	return auth.RefreshStoredTokenWithBaseURL(oauthBaseURL, clientID, path, store)
}

func statusRefreshClientID(store *auth.TokenStore) (string, error) {
	if cfg != nil && len(cfg.ClientID) > 0 {
		if !clientIDMatchesCurrentAPIBase() {
			return "", clientIDAPIBaseMismatchError()
		}
		return cfg.ClientID, nil
	}
	if len(store.ClientID) > 0 {
		return "", fmt.Errorf("stored token client_id cannot be used without a matching %s\nRun 'futu auth login' to register a client_id for the current api_base", config.KeyClientIDAPIBase)
	}
	return "", fmt.Errorf("client_id is not configured\nRun 'futu auth login' to register a client_id for the current api_base")
}

func tokenFileModTime(path string) time.Time {
	info, err := os.Stat(path)
	if err != nil {
		return time.Time{}
	}
	return info.ModTime()
}

type tokenStatus struct {
	Status     string `json:"status"`
	LoggedInAt *int64 `json:"logged_in_at"`
	ExpiresAt  *int64 `json:"expires_at"`
	ClientName string `json:"client_name,omitempty"`
	ClientID   string `json:"client_id,omitempty"`
}

type authStatusData struct {
	Token            tokenStatus       `json:"token"`
	Permissions      permissionStatus  `json:"permissions"`
	Account          *auth.AccountInfo `json:"account,omitempty"`
	QuotePermissions []string          `json:"quote_permissions,omitempty"`
	TradePermissions *[]string         `json:"trade_permissions,omitempty"`
}

type permissionStatus struct {
	Quote bool `json:"quote"`
	Trade bool `json:"trade"`
}

func newAuthStatus(store *auth.TokenStore, configuredClientID string) authStatusData {
	status := authStatusData{
		Token:            tokenStatus{Status: statusNotLoggedIn, ClientID: configuredClientID},
		QuotePermissions: []string{},
	}
	if store == nil {
		return status
	}
	status.Token.Status = statusLoggedIn
	if store.IsExpired() {
		status.Token.Status = statusExpired
	}
	status.Token.LoggedInAt = unixTimePointer(store.LoggedInAt)
	status.Token.ExpiresAt = unixTimePointer(store.ExpiresAt)
	status.Token.ClientName = store.ClientName
	if len(store.ClientID) > 0 {
		status.Token.ClientID = store.ClientID
	}
	status.Permissions = permissionStatus{
		Quote: store.Permissions.Quote,
		Trade: store.Permissions.Trade,
	}
	if accountInfoAvailable(store.Account) {
		account := sanitizeStatusAccount(store.Account)
		status.Account = &account
	}
	status.QuotePermissions = store.QuotePermissions
	if scopes, known := store.TradeScopes(); known {
		status.TradePermissions = &scopes
	}
	return status
}

func sanitizeStatusAccount(account auth.AccountInfo) auth.AccountInfo {
	account.FutuID = ""
	account.MemberID = ""
	account.AccountNo = ""
	return account
}

func unixTimePointer(value time.Time) *int64 {
	if value.IsZero() {
		return nil
	}
	seconds := value.Unix()
	return &seconds
}

func printAuthStatus(status authStatusData) error {
	if isJSONOutput() {
		return output.PrintJSONPreservingFields(os.Stdout, status, tradeScopesJSONKey)
	}
	renderStatusTable(status)
	return nil
}

func renderStatusTable(status authStatusData) {
	tw := output.NewTableWriter(os.Stdout, statusHeaderKey, statusHeaderValue)
	tw.AddRow(labelStatus, status.Token.Status)
	tw.AddRow(labelLoggedInAt, formatOptionalTime(status.Token.LoggedInAt))
	tw.AddRow(labelExpires, formatOptionalTime(status.Token.ExpiresAt))
	addStatusRow(tw, labelClientName, status.Token.ClientName)
	addStatusRow(tw, labelClientID, status.Token.ClientID)
	tw.AddRow(labelQuoteAccess, formatPermission(status.Permissions.Quote))
	tw.AddRow(labelTradeAccess, formatPermission(status.Permissions.Trade))
	if status.Account != nil {
		addAccountStatusRows(tw, *status.Account)
	}
	addStatusRow(tw, labelQuotePerms, strings.Join(status.QuotePermissions, ", "))
	if status.Token.Status != statusNotLoggedIn {
		tw.AddRow(labelTradePerms, formatTradePermissions(status.TradePermissions))
	}
	tw.Render()
}

func formatTradePermissions(scopes *[]string) string {
	if scopes == nil {
		return statusScopeUnknown
	}
	if len(*scopes) == 0 {
		return statusScopeNone
	}
	return strings.Join(*scopes, ", ")
}

func addAccountStatusRows(tw *output.TableWriter, account auth.AccountInfo) {
	addStatusRow(tw, labelAccountID, account.AccountID)
	addStatusRow(tw, labelAccountType, account.AccountType)
	addStatusRow(tw, labelAccountChan, account.AccountChannel)
	addStatusRow(tw, labelAccountName, account.Name)
	addStatusRow(tw, labelActivePkgs, strings.Join(account.ActivatedPackages, ", "))
	addStatusRow(tw, labelInactivePkgs, strings.Join(account.UnactivatedPackages, ", "))
}

func addStatusRow(tw *output.TableWriter, label, value string) {
	if len(value) > 0 {
		tw.AddRow(label, value)
	}
}

func formatPermission(allowed bool) string {
	if allowed {
		return "yes"
	}
	return "no"
}

func accountInfoAvailable(account auth.AccountInfo) bool {
	return len(account.AccountID) > 0 || len(account.AccountType) > 0 ||
		len(account.AccountChannel) > 0 || len(account.Name) > 0 ||
		len(account.ActivatedPackages) > 0 || len(account.UnactivatedPackages) > 0
}

func formatOptionalTime(value *int64) string {
	if value == nil {
		return statusNA
	}
	return time.Unix(*value, 0).Format(time.RFC3339)
}
