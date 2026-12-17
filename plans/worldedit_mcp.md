# WorldEdit schematics over MCP

## Context

MCP clients should be able to read regions of the world as WorldEdit schematics (`.we`) and place schematics into it. The transport is Lua code sent over the existing bridge.

Decisions made:
- Schematic content is passed **inline only**, nothing is read from or written to `<world>/schems/`.
- `get_worldedit_pos` returns the user's current ingame selection, so a region can be picked ingame and used by the client.
- **No backup** before writing. A `dry_run` option shows the effect first.
- Guarded by the **`worldedit` priv** only. No new feature flag; the whole MCP endpoint already requires the `api` feature.

No change to `mtui_mod` is needed.

## Tools

| Tool | Input | Output | Annotation |
|---|---|---|---|
| `get_worldedit_pos` | none | `pos1`, `pos2` of the calling user's current ingame selection, `null` if not set | read-only |
| `read_schematic` | `pos1`, `pos2` (`{x,y,z}` ints) | 1st text block: JSON summary (`pos1`, `pos2`, `count`, `bytes`); 2nd text block: raw `.we` text | read-only |
| `write_schematic` | `origin`, `content`, `dry_run` | `pos1`, `pos2`, `count`, `unknown_nodes`, `written` | destructive, idempotent |

`origin` is the position of the schematic's (0,0,0) corner. The positions from `get_worldedit_pos` can be passed on directly: both to `read_schematic`, or `pos1` as `origin`.

The `write_schematic` description states that air is not part of a schematic, so existing nodes stay in its gaps, and that writing can't be undone and ignores area protection.

Limits (constants), for reading and writing:
- **max 64 nodes per axis** (so up to 64×64×64), replaces a separate volume limit
- content max 256 KiB. At roughly 50-60 bytes per node that is about 5,000 non-air nodes, so dense regions hit this limit well before 64×64×64. The error says so and suggests a smaller region.
- coordinates within ±31000

The tool descriptions state the axis and content limits, so clients can split larger regions.

## Changes

**`types/privs.go`**: add `PRIV_WORLDEDIT = "worldedit"`.

**`web/xban.go`**: split `executeLuaResult(code)` so the timeout can be passed (`executeLuaResultTimeout(code, timeout)`). The existing function keeps its 5s. The new tools use 20s.

**`web/mcp.go`**
- `newMCPServer`: call `api.registerMCPWorldeditTools(s, claims)`.
- `addMCPTool`: if a tool function returns a `*mcp.CallToolResult`, pass it through unchanged. Otherwise the schematic would be sent twice (text and structured content).

**`web/mcp_worldedit.go`** (new): the three tools, reusing `addMCPTool`, `mcpGuard`, `mcpWrite` and `bridge.QuoteLuaString`.

*get_worldedit_pos*: returns `worldedit.pos1[name]` and `worldedit.pos2[name]`, with the name taken from the token (quoted with `QuoteLuaString`), never from the input. Other players' selections aren't readable. These tables belong to the `worldedit_commands` mod, so a missing table gives a clear error.

*Read, Lua side*
1. Assert that the `worldedit` mod is there. Go has already checked the axis lengths and coordinates (`abs(pos2-pos1)+1 <= 64`) before calling the engine.
2. `minetest.load_area`, then check one position per mapblock with `get_node_or_nil`. Fail if part of the area isn't generated, because `worldedit.serialize` would silently leave it out.
3. `worldedit.serialize`, assert the size limit, return `minetest.encode_base64(data)` and the count. Base64 is needed because Go's JSON handling corrupts binary metadata.

*Read, Go side*: decode, then rewrite bytes that aren't valid UTF-8 as Lua `\ddd` escapes, so the text survives MCP and loads back identically.

*Write, Go side*: `checkSchematic(content)` before anything reaches the engine. On LuaJIT, WorldEdit runs parts of the content as Lua in a restricted environment, so a crafted schematic could hang the server. The check:
- requires the `5:` header (current format, what WorldEdit writes)
- skips double-quoted strings, and outside of them allows only letters, digits, whitespace and `_ { } [ ] = , ; . + -`
- rejects single quotes, `--`, `..`, `[[`, `[=` and all Lua keywords except `local`, `return`, `true`, `false`, `nil`

This leaves no way to write loops, functions or string growth, while still accepting the `local _={};_[1]=...` form that `minetest.serialize` emits.

*Write, Lua side*
1. `worldedit.allocate(origin, data)` for bounds and count; assert max 64 nodes per axis and the coordinate limits, before anything is written. The size is only known after parsing, so this check is in Lua.
2. Collect unknown node names. WorldEdit skips them silently but still counts them. The parsed node list isn't public, so wrap `worldedit.allocate_with_nodes` for this one call (under `pcall`, always restored). If that function doesn't exist, `unknown_nodes` is omitted.
3. Same generated-area check as for reading.
4. Unless `dry_run`: `worldedit.deserialize(origin, data)`.

*Errors and logging*
- On `bridge.ErrTimeout`, `write_schematic` says that the write may still have happened.
- `read_schematic` and `write_schematic` create a UI log entry (event `worldedit`) with user and positions, never the content. Dry runs aren't logged.

## Tests

**`web/mcp_worldedit_internal_test.go`**: `checkSchematic` accepts plain and `local _={}` content, escaped quotes and code-like text inside strings; rejects loops, calls, concatenation, comments, long strings, single quotes, unterminated strings and other versions. UTF-8 escaping of binary bytes.

**`web/mcp_worldedit_test.go`**: with a fake engine goroutine on `Bridge.HandleGet` / `HandlePost`
- tools are hidden without the `worldedit` priv and listed with it
- `get_worldedit_pos` asks for the token's user and returns set and unset positions
- read returns two text blocks and no structured content, including binary metadata
- write sends the quoted content and passes on `dry_run`; invalid content, too-large content and bad coordinates never reach the bridge
- read accepts 64 nodes on an axis and rejects 65 without calling the bridge, also with swapped positions
- engine errors are returned as tool errors

## Verification

1. `go vet ./...` and `go test ./...`
2. End-to-end in the docker-compose dev setup, with the WorldEdit mod installed, the `worldedit` priv granted and an API token:
   - select a region ingame and check `get_worldedit_pos`, also with nothing selected
   - read a small build that includes a chest with items and a sign
   - `write_schematic` with `dry_run`, then for real at another origin; read that region and compare the contents
   - content with an unknown node reports it; an ungenerated area and a schematic with 65 nodes on one axis give clear errors, and nothing is written

   The unit tests can't prove the Lua works, so this step matters. If the dev setup can't run here, I'll say so, and the Lua stays untested against a real engine.
