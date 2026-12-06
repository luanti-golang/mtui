# Chat bridge: relay in-game chat to IRC / Discord (pluggable for Matrix etc.)

## Context
Today, relaying Luanti chat to IRC/Discord needs the separate Node.js `beerchat_proxy` service
(`/home/thomas/git/beerchat_proxy`, config = list of "remotes" with name/type/channel-mapping/system_channel).
mtui already receives every in-game chat message over the bridge (`chat_notification`) and can post into
the game (`chat_send`), so the relay can live natively in mtui: configured in the admin UI, applied live,
no extra service. Decisions made: Discord via **bot/gateway** (two-way), config in **DB + admin UI page**
behind a new `chatbridge` feature, **full-mesh** relay (game ↔ IRC ↔ Discord). Design must make adding
Matrix (and others) a matter of adding one adapter file.

No Lua mod change needed: `mtui_mod/handlers/chat.lua` already forwards beerchat channel messages /
`register_on_chat_message` + join/leave/start/stop system messages, and handles `chat_send`
(beerchat `send_on_channel` or `chat_send_all("<name> msg")`). Messages injected via `chat_send` are not
echoed back as `chat_notification`, so no loop.

## Architecture

New package `chatbridge/` (no dependency on `app`, like `mapcleaner/`):

- `chatbridge/types.go`
  - `Message{Source string /*remote name or "game"*/, Platform string, Channel string /*in-game channel*/, Username string /*empty = system msg*/, Text string, Action bool /* /me */}`
  - `Remote` interface (the extension point):
    ```go
    type Remote interface {
        Name() string
        Start(ctx context.Context, in chan<- *Message) error // connect, reconnect loop, push inbound msgs
        Send(msg *Message) error                              // outbound, adapter formats + maps channel
        Status() RemoteStatus                                 // connected, last error, since
    }
    ```
  - Factory registry: `Register(platform string, f func(cfg RemoteConfig) (Remote, error))`; adapters register in `init()`.
- `chatbridge/config.go`
  - `Config{Remotes []RemoteConfig}`; `RemoteConfig{Name, Type ("irc"|"discord"|later "matrix"), Enabled bool, SystemChannel string, Channels map[string]string /*ingame → remote*/, RelayToRemotes bool /*default true, mesh*/, Settings json.RawMessage /*platform-specific*/}`.
  - Platform settings structs: `IRCSettings{Host, Port, TLS, Nick, Password, SASL bool}`, `DiscordSettings{Token}`.
  - `Validate()` (unique names, known type, required fields), `Redact()` (replace password/token with `"***"`) and `MergeSecrets(old)` (keep stored secret when incoming value is `"***"`) so secrets never go back to the browser.
- `chatbridge/format.go` – shared formatting: `<user@Remote> text`, `* user@Remote text`, system as plain text; Discord bolds name; mentions/escapes sanitized (Discord `@everyone`, IRC newlines/length split at ~400 bytes).
- `chatbridge/manager.go` – `Manager`
  - `Apply(cfg *Config)`: stop all running remotes (cancel ctx, wait), start enabled ones. Safe to call repeatedly (live reload).
  - `Dispatch(msg)`: fan-out to every remote except `msg.Source`; skip remote→remote when `RelayToRemotes=false`; system msgs go to each remote's `SystemChannel` mapping.
  - Inbound loop: messages from remotes → `Dispatch` (other remotes) + callback `OnRemoteMessage(msg)` supplied by app, which sends into game.
  - Unknown remote channel → drop (debug log). Sends done via per-remote buffered queue (goroutine) so a slow remote never blocks others.
  - `Status() []RemoteStatus`.
- `chatbridge/irc.go` – adapter using `github.com/ergochat/irc-go/ircevent` (TLS, SASL, auto-reconnect, nick handling). Joins mapped channels on connect; PRIVMSG/ACTION → inbound; ignores own nick.
- `chatbridge/discord.go` – adapter using `github.com/bwmarrin/discordgo`. Intents: guild messages + message content. Channel mapping by channel **ID** (names are ambiguous; UI label says so); ignores own/bot messages; uses `ContentWithMentionsReplaced()`.
- Future `chatbridge/matrix.go` (`maunium.net/go/mautrix`): only a new adapter + settings struct + UI form section; documented in the package doc comment. Not implemented now.

Wiring into mtui:
- `types/feature.go`: `FEATURE_CHATBRIDGE = "chatbridge"`; `app/features.json`: `{"name":"chatbridge","description":"Bridge ingame chat to IRC/Discord","experimental":true}`.
- `types/config_entry.go`: `ConfigChatbridgeSettings ConfigKey = "chatbridge_settings"` (JSON in existing `config` table – no migration).
- `app/chatbridge.go`: `ChatBridge` service (pattern of `app/mapcleaner.go` `loadJSON/saveJSON`): `GetConfig()`, `SetConfig()` (validate, merge secrets, save, `Reload()`), `Reload()` (applies config if `IsFeatureEnabled(FEATURE_CHATBRIDGE)`, else `Apply(empty)`), `OnGameMessage(*command.ChatMessage)`, and the `OnRemoteMessage` callback: `Bridge.SendCommand(COMMAND_CHAT_SEND, &ChatMessage{Channel, Name: user+"@"+remote, Message})` + `ChatLogRepo.Insert` so the web-UI chat shows it too.
- `app/app.go`: add `ChatBridge *ChatBridge` field, construct next to `NewMapCleaner` (line ~82).
- `events/chat.go` `chatLoop`: after the insert, call `a.ChatBridge.OnGameMessage(msg)` (empty `Name` = system message).
- `web/chat_log.go` `sendChat`: also call `OnGameMessage` so messages typed in the web UI reach IRC/Discord.
- `jobs/jobs.go`: `go a.ChatBridge.Reload()` at startup.
- `web/features.go` `SetFeature`: call `a.app.ChatBridge.Reload()` after toggling so enabling/disabling takes effect live.
- `web/chatbridge.go` + `web/setup.go`: subrouter `/api/chatbridge` with `SecureHandler(PrivCheck(PRIV_SERVER), FeatureCheck(FEATURE_CHATBRIDGE))` (same as mapcleaner, setup.go:108):
  - `GET /config` (redacted), `POST /config` (validate → 400 with message, save, reload, `CreateUILogEntry`), `GET /status`.

Frontend (Vue SFC, pattern of `MapCleaner.vue`):
- `public/js/api/chatbridge.js` (`protected_fetch`): `get_config`, `set_config`, `get_status`.
- `public/js/components/pages/administration/ChatBridge.vue`: list of remotes as cards (name, type select, enabled toggle, status badge connected/error polled every 5s), type-specific settings section (IRC: host/port/TLS/nick/password/SASL; Discord: token), channel-mapping table (in-game channel → remote channel, add/remove rows), system channel select, "relay to other remotes" checkbox; add/remove remote; Save with toast. Type sections in a small per-platform component map so Matrix later is one more component.
- `public/js/routes.js` (`/chatbridge`, `requiredPriv: "server"`), `util/breadcrumbs.js` (`CHATBRIDGE`, icon `tower-broadcast`), `util/nav.js` (visible: `has_priv("server") && has_feature("chatbridge")`).

## Tests
- `chatbridge/manager_test.go` with a fake `Remote` registered under type `"fake"`: mesh fan-out, no echo to source, `RelayToRemotes=false`, system-channel routing, unmapped channel dropped, `Apply` restart/stop.
- `chatbridge/config_test.go`: validate, redact, merge secrets.
- `chatbridge/format_test.go`: formatting, IRC line splitting, Discord mention neutralizing.
- `web/chatbridge_test.go` (pattern of `web/mapcleaner_test.go`): feature gate, priv, config roundtrip never returns secrets.

## Verification
1. `go test ./...` and `go vet ./...`; frontend lint/build as in CI (`npm run lint` / build per repo setup).
2. Manual end-to-end: run mtui with dev server + `mtui_mod`, enable `chatbridge` feature, configure an IRC remote (e.g. a test channel on Libera with TLS) and a Discord bot in a test guild mapping `main`. Check: in-game chat → IRC + Discord; IRC → game (`<nick@IRC>`) and → Discord; Discord → game and IRC; join/leave shows on system channel; web-UI chat message → remotes; status badges; disable feature → bots disconnect; edit config → live reconnect; GET config shows `***` for secrets.

## Commit
Per memory: commit on master and push only when the user asks.
