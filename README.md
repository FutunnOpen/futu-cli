# futu-cli

Futu CLI is a command-line tool for Futu OpenAPI workflows, including OAuth login, market data queries, trading operations, crypto trading, configuration, and self-update.

## Install

The shell installers are the recommended path because they do not require Node.js.

macOS / Linux:

```bash
curl -fsSL https://raw.githubusercontent.com/FutunnOpen/futu-cli/main/scripts/install.sh | sh
```

Restart the terminal after installation, then verify:

```bash
futu version
```

Windows PowerShell:

```powershell
iwr -UseBasicParsing https://raw.githubusercontent.com/FutunnOpen/futu-cli/main/scripts/install.ps1 -OutFile install.ps1
powershell -ExecutionPolicy Bypass -File .\install.ps1
```

npm:

```bash
npm install -g github:FutunnOpen/futu-cli --install-links=true
```

The npm wrapper requires Node.js 18 or newer and npm 9 or newer. `--install-links=true` is recommended for GitHub installs so npm copies the packed package instead of linking to a temporary git checkout.

The scoped npm registry package is not published yet. After it is published, this will also be available:

```bash
npm install -g @futunn/futu-cli
```

If npm reports `spawn sh ENOENT`, configure the lifecycle script shell:

```bash
npm config set script-shell /bin/sh
```

If npm reports `uv_cwd` or `getcwd`, run the install from an existing directory:

```bash
cd ~
npm install -g github:FutunnOpen/futu-cli --install-links=true
```

If you use nvm, make sure `node` and `npm` come from the same Node installation before installing:

```bash
which node
which npm
node -v
npm -v
npm prefix -g
```

## Quick Start

Initialize configuration and sign in:

```bash
futu config init
```

Check authentication and API connectivity:

```bash
futu auth status
futu check
```

Run a quote query:

```bash
futu quote US.AAPL
```

List simulated trading accounts:

```bash
futu sim account list
```

## Update

Check whether a newer stable GitHub Release is available:

```bash
futu update --check
```

Apply the latest stable release:

```bash
futu update
```

If installed from GitHub through npm, reinstall from GitHub:

```bash
npm install -g github:FutunnOpen/futu-cli --install-links=true
```

After the package is published to the npm registry, use:

```bash
npm update -g @futunn/futu-cli
```

## Configuration

List configuration:

```bash
futu config list
```

Common keys:

```text
api_base
client_id
client_id_api_base
client_id_oauth_base
redirect_uri
default_account
token_file
auto_update
```

`config list --format json` returns a string-valued object and omits blank values; `config get <key>` prints plain text. Loading configuration can create a default file. `config init` starts login.

`client_id` is bound to both `client_id_api_base` and `client_id_oauth_base`. If either binding is missing or does not match the current `api_base`, `futu auth login` registers and saves a new `client_id` instead of reusing the old one.

## Telemetry

Business HTTP requests made through the reporting-enabled client produce a report per attempt to `https://ai-report.futunn.com`. The report uses the session's OAuth access token so support can trace a failed or slow request. OAuth, login account-metadata lookup, connectivity checks, and update requests are outside this reporting path.

A report can include the command name, HTTP method, API path, status code, duration, CLI version, platform, agent name, and request and response data. Masking applies to structured fields, with broader masking for securities, account, and crypto payloads. It does not imply that every path, error string, or non-JSON response is scrubbed. There is no setting to turn reporting off.

## Commands

Most commands support `--format json` for JSON output and `--format table` (default) for tabular output. Commands that interact with an account accept `--account <account-id>`; use `futu account list` to find the ID. Securities quote/trading symbols use `MARKET.CODE`, for example `US.AAPL`, `HK.00700` or the event contract `KS.KXNFLGAME-26DEC07DALSEA-SEA`; crypto symbols keep their pair format, for example `BTCUSD`.

### Authentication

| Command | Description |
|---------|-------------|
| `futu auth login` | Start a new OAuth2 authorization (including when already signed in) |
| `futu auth login --reuse-token` | Reuse or refresh the existing token before starting a new authorization |
| `futu auth login --no-browser` | Print the authorization URL instead of opening a browser; paste the callback URL back |
| `futu auth status` | Show the OAuth client ID, token expiry, account ID, and quote and trade permissions |
| `futu auth status --format json` | Show local authentication status as JSON |
| `futu auth logout` | Clear the local token file and any legacy keyring token; no server-side call |
| `futu auth register` | Re-register the OAuth2 client (only if the registered client needs resetting) |
| `futu check` | Check local session state and independently probe API reachability |
| `futu check --format json` | Return `session.token` and `connectivity.api.ok`; check both rather than relying on the exit code |

Run `futu auth login` to change granted permissions; no logout is needed. The CLI keeps the current token until the exchange succeeds. If you cancel or the exchange fails, the token is not replaced. Use `--no-browser` for manual authorization. Scripts that relied on `auth login` returning without a browser prompt when a valid token already exists can use `--reuse-token` to keep that behavior.

`auth status --format json` reports the OAuth client ID as `token.client_id`, using the local client configuration if the token has no client ID. `trade_permissions` lists the recorded OAuth scopes, such as `trade:read` and `trade:write`, separately from the existing `permissions.trade` summary. An empty list means no trade scopes were granted; an omitted field means scope details are unavailable (`unknown` in the table for a stored token).

`auth status` may refresh and save an expired or near-expiry token, or migrate a legacy keyring token. `check` does not verify the token against a business endpoint.

### Market Data

| Command | Description |
|---------|-------------|
| `futu quote <symbol...>` | Query real-time quotes for one or more securities |
| `futu quote subscribe` | Subscribe to real-time quote, order book, ticker, or K-line pushes |
| `futu basicinfo <symbol...>` | Query static security information |
| `futu snapshot <symbol...>` | Query market snapshots in batch |
| `futu kline <symbol>` | Query recent K-line/candlestick data |
| `futu history-kline <symbol>` | Query historical K-line data; supports `--start`, `--end`, and pagination via `--next-time` |
| `futu ticker <symbol>` | Query recent time-and-sales ticks |
| `futu rt-data <symbol>` | Query intraday time-sharing data |
| `futu order-book <symbol>` | Query order book depth; `futu depth <symbol>` is an alias |
| `futu rank [type]` | Query market rankings such as volume, turnover, gainers, losers, and amplitude |
| `futu option chain <symbol>` | Query option chains |
| `futu broker <symbol>` | Query broker queues; use `--view history` for historical broker data |
| `futu capital <symbol>` | Query capital flow; use `--view history` or `--view distribution` for other views |
| `futu company <symbol>` | Query company profile, executives, executive background, or operational efficiency |
| `futu corporate-actions <symbol>` | Query dividends, splits, buybacks, or rehab data |
| `futu economic-calendar [keyword]` | Query hot economic events or search economic calendar items |
| `futu financials <symbol>` | Query financial statements, revenue breakdown, and earnings-related data |
| `futu ipo-list` | Query IPO lists by market |
| `futu option-data <symbol>` | Query option expiration, strategy, spread, exercise probability, or volatility data |
| `futu plate [symbol]` | Query plate lists, plate stocks, or owner plates |
| `futu research <symbol>` | Query analyst consensus, Morningstar reports, or rating summaries |
| `futu search [keyword]` | Search community content, news, or securities by keyword. Default `--type` is `community`; also accepts `--keyword` |
| `futu shareholders <symbol>` | Query shareholder overview, institutional holders, holding changes, and insider data |
| `futu short <symbol>` | Query short volume or short interest |
| `futu valuation [symbol]` | Query valuation detail, plate stocks, index stocks, or index plates |
| `futu watchlist [symbol...]` | List watchlists or add/delete/move securities |
| `futu future-info <symbol...>` | Query futures contract information |
| `futu market-state <symbol...>` | Query market state for one or more symbols |
| `futu combo-option-quote` | Query combo option quotes; requires `--combo-list` JSON |
| `futu referencefuture-list <symbol>` | Query related futures contracts |
| `futu stock-screen` | Run stock screening queries |
| `futu warrant-screen` | Run warrant screening queries |
| `futu option-screen` | Run option screening queries |
| `futu trading-days` | Query trading days by market and date range |

Examples:

```bash
futu quote HK.00700 US.AAPL --format json
futu quote subscribe --symbols HK.00700,US.AAPL --types quote,order_book --duration 20s
futu quote subscribe --symbols US.AAPL --types kline --kline-period 1m
futu kline US.AAPL --ktype 1 --format json
futu capital HK.00700 --view history --period-type WEEK --format json
futu search AAPL --format json
futu plate --view list --market HK --plate-class INDUSTRY --format json
futu trading-days --market US --start 2026-10-01 --end 2026-10-31 --format json
```

`futu quote subscribe` requires comma-separated `--symbols` and accepts comma-separated `--types`: `quote` (default), `order_book`, `ticker`, and `kline`. For K-lines, `--kline-period` defaults to `1m` and `--kline-adjust` defaults to `none`. The command stops after `--duration` (default `20s`, maximum `30m`) or `--max-messages` subscribed pushes (default `50`; `0` removes the message limit).

Each server message is printed to stdout as one JSON line. A successful subscription acknowledgement has `ret_code` 0 and `data.id` `sub-1`; pushes have a `type` of `QUOTE`, `ORDER_BOOK`, `TICKER`, or `KLINE`. `BROKER_QUEUE` may accompany `order_book` for eligible symbols and counts toward the message limit; `MARKET_STATE` is printed but does not count. Server errors terminate the command with an error message.

The command authenticates using the stored OAuth token, which is not printed, and connects to the [quote push WebSocket](https://open.futunn.com/zh-cn/api/quote/push/overview) at `wss://webapi-quote.futunn.com/ws` (derived from `api_base`). It keeps the connection alive, refreshes the token about every five minutes, and reconnects and resubscribes after a disconnect.

### Trading

Securities and crypto order writes default to dry-run. The first call validates and previews the request, returns a three-digit confirmation code, and does not submit. Re-run the same command with `--execute <code>` to place, modify, or cancel. If a successful placement response has no order ID, the result is unknown; check current and historical orders before retrying.

Securities order buy, sell, place, modify, and cancel accept `--client-request-id` (16–64 ASCII letters, digits, `-`, or `_`). If omitted, the CLI generates a UUID when the operation is submitted and prints it to stderr before sending the request. Automatic retries reuse that key. For a later manual retry within 10 minutes, pass the same key with `--client-request-id` and keep the request identical; a newly generated key is a new request. If the result is uncertain, check order status before retrying. The CLI shows replay status on stderr. If the server returns `Retry-After` on an error, the CLI stops automatic retries and reports the requested wait time.

| Command | Description |
|---------|-------------|
| `futu account list` | List authorized trading accounts; the Account ID is used as `--account` |
| `futu account funds` | Query account funds (total assets, cash, market value, buying power, P/L, risk status) |
| `futu position` | List positions; filter by `--symbol US.AAPL` or P/L ratio |
| `futu order buy <symbol> <qty>` | Preview a buy order (market/limit/stop/limit_if_touched); submit with `--execute`. `qty` is a decimal string. JP accounts with more than one sub-account need `--sub-acc-id` |
| `futu order sell <symbol> <qty>` | Preview a sell order; submit with `--execute`. Same quantity and `--sub-acc-id` rules as buy |
| `futu order place <qty>` | Preview a generic securities order (SELL_SHORT, BUY_BACK, conditional, multi-leg) |
| `futu order modify <order-id>` | Preview order qty/price/trigger changes; requires `--exchange`; submit with `--execute`. `--qty` is a decimal string |
| `futu order cancel <order-id>` | Preview cancel; requires `--exchange`; submit with `--execute` |
| `futu order list` | List open orders. Supports `--market`, `--page-size` (1–100, default 50), and an optional starting `--page-flag`. Later pages are fetched automatically |
| `futu order history` | List historical orders. Supports `--market`, `--symbol US.AAPL`, `--start`/`--end` (microseconds; omitted means the server uses a 90-day window), `--page-size`, and an optional starting `--page-flag` |
| `futu order detail <order-id> [order-id...]` | Batch query order details; up to 100 IDs; requires `--exchange` |
| `futu order max-qty <symbol>` | Query max buy/sell/sell-short/buy-back quantities and margin requirements. JP accounts with more than one sub-account need `--sub-acc-id` |
| `futu deal` | List today's filled trades. Supports `--market`, `--page-size` (1–100), and an optional starting `--page-flag` |
| `futu deal history` | List historical filled trades. Supports `--market`, `--symbol US.AAPL`, `--start`/`--end` (microseconds; omitted means a 90-day window), `--page-size`, and an optional starting `--page-flag` |

Examples:

```bash
futu order buy US.AAPL 1 --type limit --price 180 --client-request-id <unique-request-id>
futu order buy US.AAPL 1 --type limit --price 180 --client-request-id <unique-request-id> --execute <confirmation_code>
futu order cancel <order-id> --exchange US --execute <confirmation_code>
```

### Simulated Trading

Simulated trading commands are grouped under `futu sim`. If `--account` is omitted, the CLI uses the first simulated account returned by `futu sim account list`.

| Command | Description |
|---------|-------------|
| `futu sim account list` | List simulated trading accounts |
| `futu sim account funds` | Query simulated account funds and assets |
| `futu sim position` | List simulated positions; supports `--market` |
| `futu sim order list` | List active simulated orders |
| `futu sim order history` | List historical simulated orders; supports `--start`/`--end`, `--page-size`, and `--next-key` |
| `futu sim order max-qty <symbol>` | Query max simulated buy/sell quantity for a symbol |
| `futu sim order buy <symbol> <qty>` | Place a simulated buy order |
| `futu sim order sell <symbol> <qty>` | Place a simulated sell order |
| `futu sim order place <qty>` | Place a generic simulated order; direction via `--side` and symbol via `--symbol` |
| `futu sim order modify <order-id>` | Modify simulated order; requires both `--qty` and `--price` |
| `futu sim order cancel <order-id>` | Cancel a simulated order |

Examples:

```bash
futu sim account list --format json
futu sim account funds --format json
futu sim position --market US --format json
futu sim order max-qty US.AAPL --market US --format json
futu sim order buy US.AAPL 1 --market US --type market --format json
futu sim order modify <order-id> --market US --qty 2 --price 181 --format json
futu sim order cancel <order-id> --market US --format json
```

### Crypto

| Command | Description |
|---------|-------------|
| `futu crypto account list` | List accounts authorized for crypto trading |
| `futu crypto balance` | Query crypto account total balance (cash + digital assets) |
| `futu crypto max-qty <symbol>` | Query max cash buy quantity, max sell quantity, and max cash buy amount |
| `futu crypto order place <symbol>` | Preview a crypto order; direction via `--side`; supports `--qty` or `--cash-qty`; submit with `--execute` |
| `futu crypto order buy <symbol>` | Preview a crypto buy order; supports `--qty` or `--cash-qty`; submit with `--execute` |
| `futu crypto order sell <symbol>` | Preview a crypto sell order; `--cash-qty` not supported; submit with `--execute` |
| `futu crypto order modify <order-id>` | Preview price/qty/conditional changes; requires `--order-version`; submit with `--execute` |
| `futu crypto order cancel <order-id>` | Preview cancel; submit with `--execute` |
| `futu crypto order list` | List open crypto orders; supports `--page-size` and `--page-flag` |
| `futu crypto order history` | List historical crypto orders; defaults to last 3 months; supports `--symbol`/`--start`/`--end` |
| `futu crypto order detail <order-id> [order-id...]` | Batch query crypto order details; up to 20 IDs |
| `futu crypto deal <order-id>` | Query trade fills for a specific order; supports `--group-by-order` |
| `futu crypto deal history` | List historical crypto fills; defaults to last 3 months; supports `--group-by-order` |

## Release Assets

Official releases are published from GitHub Actions. The release tag, GitHub Release, binary version, and asset names must use the same version, for example `v0.1.0`.

Each release includes platform archives, a checksum file, and an ECDSA signature over the checksum file:

```text
futu_v0.1.0_darwin_amd64.tar.gz
futu_v0.1.0_darwin_arm64.tar.gz
futu_v0.1.0_linux_amd64.tar.gz
futu_v0.1.0_linux_arm64.tar.gz
futu_v0.1.0_linux_musl_amd64.tar.gz
futu_v0.1.0_linux_musl_arm64.tar.gz
futu_v0.1.0_windows_amd64.zip
futu_checksums.txt
futu_checksums.txt.sig
```

Installers and `futu update` verify `futu_checksums.txt.sig` with the embedded release public key before trusting checksums or replacing the binary. Archives also include a `VERSION` file that is checked without executing the downloaded binary.

## Development

```bash
go test ./...
scripts/build-release.sh v0.1.0
```

## License

MIT
