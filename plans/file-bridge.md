# File bridge: app <-> mod communication without HTTP

Status: proposed, nothing implemented or prototyped yet. Engine behaviour marked with (*) has to be verified first.

## Context
The mod talks to the app over HTTP: it long-polls `GET /api/bridge` for commands and sends events and
responses with `POST /api/bridge`. This needs `secure.http_mods`, a reachable url (`mtui.url`) and a shared
key (`mtui.key`).

The app already needs the world directory on a local disk and mods can read and write there under normal mod
security (*). A spool directory in the world dir can therefore replace HTTP. HTTP stays available and remains
the default, it is the only option if app and game don't share a filesystem.

The command format (`type`, `id`, `data`) and all command handlers stay unchanged. Only `bridge/web.go` and
`bridge_rx.lua` / `bridge_tx.lua` in `mtui_mod` know about HTTP.

## Alternatives considered

| Option | Why not |
|---|---|
| Two append-only JSONL files | Works, but needs rotation, persisted offsets and handling of half-written lines |
| Rows in `mod_storage.sqlite` | Lock contention with the engine, which batches its writes (*) |
| Own SQLite file | Needs `lsqlite3` and a trusted mod |
| Unix socket | Needs `luasocket` and a trusted mod |
| Named pipe | Reads in plain Lua block and can freeze the server |

## Design

```
<world>/mtui_bridge/
  to_game/<session>-<seq>.json   # written by the app, consumed by the mod
  to_app/<session>-<seq>.json    # written by the mod, consumed by the app
```

- **File content:** one batch, the same JSON array as in the HTTP body. Empty batches are not written.
- **File name:** `session` is the start time of the writer, `seq` a counter. Both zero-padded, so that sorting
  by name gives the order.
- **Write:** temp file in the same directory, then rename. App: `os.Rename`. Mod: `minetest.safe_file_write` (*).
- **Read:** list the directory, ignore everything not ending in `.json`, sort, then for each file: read, delete,
  process. If the delete fails the file is *not* processed, otherwise its commands would run again on every poll.
- **Invalid files:** log and delete.
- **Polling:** every 100 ms on both sides. No inotify, it is unreliable on some docker and network mounts.
- **Limit:** at most 1000 files per direction, the writer drops the oldest (like the in-memory queue).

### Startup
- **Mod:** deletes everything in `to_game`, so that old lua, chat or password commands are not executed.
  Difference to HTTP: commands queued while the game is down are lost.
- **App:** imports the files in `to_app`, events from while it was down are kept. Commands with an `id` are
  skipped, they are responses to requests of the previous process. Imported log entries get the import time,
  the mod does not send a timestamp.

### Shutdown
The mod writes the last batch synchronously in `register_on_shutdown`. With HTTP this is an async request that
may never be sent.

## App changes (mtui)

1. `bridge/bridge.go`
   - `ExecuteCommand`: register the handler *before* queueing the command. Today a fast response can be lost,
     which is only hidden by the 100 ms batching.
   - Move the transport-neutral parts out of `web.go`: `Dispatch(cmds)` (from `HandlePost`) and
     `Collect(delay)` (from `collectCommands`).
   - `Dispatch` drops a command if a handler is busy for more than 10 ms. The import at startup has to wait
     longer, or a backlog loses events.
2. `bridge/web.go`: use `Dispatch` / `Collect`, no change in behaviour.
3. `bridge/file.go`: `FileTransport` with the directory as parameter and a stoppable read and write loop.
4. `types/config.go`: `BRIDGE_TRANSPORT` env, `http` (default) or `file`, anything else is a startup error.
   Only one transport is active, two would compete for the same queue: with `file` the `/api/bridge` GET and
   POST routes are not registered.
5. `app/mods.go` `CreateMTUIMod`: with `file` set `mtui.transport = file` and skip `mtui.url`, `mtui.key` and
   `AddHTTPMod`. `ensureGitMod` calls `AddHTTPMod` for every mod, this has to become optional.
6. `web/filebrowser*.go`: block `mtui_bridge`, see below.
7. `README.md`, `docker-compose.yml`: document the setting.

## Mod changes (mtui_mod)

1. `settingtypes.txt`: `mtui.transport` enum, `http` (default) or `file`.
2. `init.lua`: call `request_http_api()` and require `mtui.key` only for `http`.
3. Split the transport from the queue and handler logic:
   - `transport_http.lua`: the current `http.fetch` calls
   - `transport_file.lua`: the spool directory
   - `bridge_rx.lua` / `bridge_tx.lua`: handlers, batching and metrics, independent of the transport
4. `transport_file.lua` has to keep a reference to the original `minetest.log`. `log_file.lua` replaces it with a
   version that sends every message over the bridge, a failing write would otherwise trigger itself.

## Security
- Write access to `to_game` means executing lua in the game, and join passwords pass through it.
- The file browser (`server` priv) covers the whole world dir. Without a block it would bypass the `luashell`
  feature switch. Affected: browse, size, zip, unzip, mkdir, upload, append, download, delete and rename (source
  and target). The check has to run on the cleaned path, zip downloads of a parent directory have to skip it.
- The app creates the directories with mode `0700`, or fixes the mode if the mod was first.
- App and game have to run as the same user, or the permissions have to be widened by the admin.
- Other mods can read and write the spool too. They already run code in the same lua environment.

## Risks
- File access in the mod runs on the main thread. Fine on a local disk, network filesystems can cause lag and are
  not supported.
- `safe_file_write`, `get_dir_list` and `os.remove` in the world dir with mod security enabled are assumed to
  work (*). Check with a small test mod before anything else.

## Steps
1. Verify the (*) assumptions on the luanti version in `docker-compose.yml`.
2. App: handler order fix and `Dispatch` / `Collect` refactoring. Useful on its own.
3. App: `FileTransport`, config and file browser block.
4. Mod: transport split and `transport_file.lua`.
5. App: `CreateMTUIMod` and documentation. After the mod release, older mod versions ignore `mtui.transport`.

## Verification
- `bridge/file_test.go`: roundtrip, order, temp files ignored, invalid file removed, failed delete not processed,
  file limit, startup import without responses.
- `bridge/bridge_test.go`: an immediate response is not lost.
- `web/filebrowser` tests: every endpoint rejects `mtui_bridge`, also for paths like `/./mtui_bridge` and
  `//mtui_bridge`.
- Existing HTTP bridge tests pass unchanged.
- Manual, with docker compose and `file` on both sides, mtui not in `secure.http_mods`: healthcheck, chat in both
  directions, lua shell, skin change, stats. Restart app and game separately and check that no old command runs and
  that log entries from the app downtime show up.

## Open questions
- Make `file` the default for new installs once it is proven?
- Is losing commands sent while the game is down acceptable, or should some types survive a restart?
