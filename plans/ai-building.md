# Better AI-assisted building over MCP

## Context
An agent session used the `mtui-dev` MCP server to build on a dev server: it cleared a forest
plot and built a two-story stone house (furnished with homedecor, plus a basement and a roof
terrace), then a garden terrace, a ring road with a 48-block ramp, and a 60-block-wide Japanese
house with an attic. Every build worked in the end, but most of the effort went into recreating
the same helpers in each `execute_lua` call, and into checking results the agent could not see.

The tools used: `read_schematic` / `write_schematic`, `get_worldedit_pos`, `get_pointed_node`,
`execute_chatcommand` (WorldEdit, `//lua`) and `execute_lua`. The build work itself ran almost
entirely through `execute_lua`, because the schematic tools cap the text size (256 KiB) and the
agent would have had to write every node into the call.

## Problems found

| # | Problem | Workaround used | Cost |
|---|---|---|---|
| 1 | No way to look up node names, `paramtype2`, collision boxes or aliases | `execute_lua` wrote `registered_nodes` to a file in the world dir, read through `docker compose exec` | Only works on the dev setup |
| 2 | Orientation (`param2`) differs per node type: facedir, wallmounted, colorwallmounted (homedecor/unifieddyes), stairs, moreblocks slopes and outer corners | A stand-in player object (`get_look_dir`, `get_player_name`, …) to call each node's `on_place`, copied into almost every call | Big, error-prone calls |
| 3 | Multi-node furniture (desk, bed, sofa) expands into neighbouring nodes; placement fails without an error when a neighbour is not `buildable_to` (tatami mat) | Read back each node afterwards, then remove and retry | Extra round trips |
| 4 | No heightmap / terrain survey | 5 slightly different hand-written scan loops, each skipping leaves, trees and plants | Slow, repeated |
| 5 | No undo; MTG WorldEdit has none and `set_node`/VoxelManip neither | None; only the `read_schematic` output kept in the transcript | Every large build was a one-way change |
| 6 | The agent cannot see the result | Counting nodes by name after each step | Can't catch wrong rotation, bad proportions or a sloppy roof |
| 7 | `execute_lua` stops after 5 s, on the main thread | Every large step rewritten for VoxelManip | Boilerplate |
| 8 | A Lua syntax error returns `attempt to call upvalue 'fn' (a nil value)` | Guessing (it was an invalid table key) | Confusing |
| 9 | Installing mods changes names: moreblocks aliases `stairs:slab_stone` to `moreblocks:slab_stone` | Discovered when a resurface step skipped 72 nodes | One failed pass |

`execute_chatcommand` used to return `success:false` with an empty message for WorldEdit commands.
`mtui_mod/handlers/execute_command.lua` now returns the captured chat messages, so that one is fixed.

## Proposal

Three layers, each useful on its own. The Go tools can follow the pattern of
`web/mcp_worldedit.go`: Lua code templated in Go and run over the existing `lua` bridge command,
so most of this needs **no change to the Lua mod**.

### 1. Build helper library (largest gain)
A Lua table `build` available to `execute_lua` code, so a whole room comes down to a few lines.
Two ways to ship it:
- **a)** a Lua prelude, embedded in Go (`web/mcp_build.lua` via `go:embed`), sent with every `execute_lua`. No mod change, versioned with mtui.
- **b)** a file in `mtui_mod` (`build.lua`), loaded once. Less traffic per call, but it needs a mod release.

Prefer **a)** to start; move to **b)** if the prelude gets big.

```lua
-- geometry, all VoxelManip based and journaled for undo
build.box(p1, p2, node, param2)
build.hollow(p1, p2, node)                         -- shell, interior cleared
build.clear(p1, p2)                                -- to air
build.foundation(p1, p2, top_y, node)              -- fill down to the ground, clear above
build.walls(p1, p2, node, {doors={...}, windows={...}, posts={node=..., every=4}})
build.roof_hip(p1, p2, y, {slope=..., outer=..., ridge=...})  -- also roof_gable, roof_flat
build.stairs(from, dir, steps, node)               -- clears headroom, cuts the floor above

-- placement
build.place(node, pos, {facing="north"|"south"|"east"|"west", on="floor"|"wall"|"ceiling"})
  -- standard stand-in player, calls on_place, checks the result,
  -- clears non-buildable_to neighbours (or reports them) for multi-node items
build.facing_param2(node, dir)                     -- per paramtype2, incl. slopes / outer corners

-- survey
build.heightmap(p1, p2)                            -- ground height per column, ignores vegetation
build.count(p1, p2)                                -- node name -> count

-- undo
build.begin("japanese house")                      -- opens a journal entry
build.undo(id) / build.list_journal()
```

The facing rules found in this session go into `facing_param2`, so nobody has to rediscover them:
- stairs and slopes, `param2=0`: the high side faces +z (`1` → +x, `2` → -z, `3` → -x).
- moreblocks `*_outer`, `param2=0`: the high corner is at (-x, +z).
- MTG doors and colorwallmounted homedecor: place them with `on_place` instead of computing `param2`.

### 2. New MCP tools (in `web/mcp_build.go`)
- **`search_nodes`** `{query, mod, group, limit}`: name, description, drawtype, paramtype2,
  collision/selection box, groups, `buildable_to`, plus the alias that maps to it. Fixes problems 1 and 9.
- **`get_heightmap`** `{pos1, pos2, step}`: a compact grid of the ground y (vegetation ignored), plus water flags. Fixes problem 4.
- **`snapshot`** / **`restore`** / **`list_snapshots`**: save a region on the server
  (`worldedit.serialize` into mod storage or `world/schems/mtui_*.we`) and get an id back;
  `write_schematic` and the build library snapshot first, automatically. Fixes problem 5.
  Needs a size cap and a retention limit.
- **`render_region`** `{pos1, pos2, view: "top"|"iso"|"section", y}`: a PNG returned as MCP image content.
  It needs one colour per node (from the texture average, like mapserver's `colors.txt`) plus simple
  shading. The top view and vertical sections are enough to check layouts; an isometric view is nicer
  for roofs. Fixes problem 6, and changes the most about build quality.
- **`execute_lua`**: report `loadstring` errors (with line number) instead of calling `nil`.
  Optional `timeout` (raised up to a set maximum) for long VoxelManip jobs. Fixes problems 7 and 8.

All write tools stay behind `PRIV_SERVER` / `FEATURE_LUASHELL` (or `worldedit`), and each run is
recorded in the UI log, as `execute_lua` does today.

### 3. Skill: `luanti-building`
A skill next to the existing `luanti-worldedit` skill. It holds knowledge, not code:
- **Workflow:** survey (`get_heightmap`) → plan with coordinates → `snapshot` → build in stages
  (shell, roof, interior, furniture, landscape) → check with `render_region` → report, with the
  snapshot id for undo.
- **Conventions:** the facing table above; floor y = block below the feet; doors need 2 blocks of air;
  2-wide furniture needs buildable neighbours.
- **Pitfalls:** water spreads into air at the same level, gravel and sand fall, aliases change after
  mod installs, VoxelManip does not run `on_construct` (chests, ovens: use `build.place`),
  the area must be generated (`ignore`).
- **Style palettes:** node sets for Japanese, stone/medieval and sci-fi (`scifi_nodes`) builds:
  walls, posts, roof, floor, light, furniture.

A skill alone helps least: without layer 1 it can only teach the agent to paste the same
workarounds more reliably.

## Phases
1. **Skill** (workflow, conventions, pitfalls). Small, useful right away, will be updated as the tools arrive.
2. **`search_nodes`, `get_heightmap`, better `execute_lua` errors.** Small Go tools with inline Lua, plus tests like `mcp_worldedit_test.go`.
3. **Build library with journal / undo, and `snapshot`/`restore`.** The largest gain in reliability.
4. **`render_region`.** The most work and the biggest gain in quality; reuse the color mapping from mapserver.

## Open questions
- Snapshot storage: mod storage (simple, but grows the DB) or `.we` files in the world dir (easy to inspect, needs cleanup)?
- Should `build.*` also work for WorldEdit-privileged players without `server` priv (a limited API), or stay with Lua-shell users only?
- `render_region` in Go (mapparser reads `map.sqlite` directly, so the server is not loaded) or in Lua (always current, but slower)? Go fits better with the existing mapparser dependency.
