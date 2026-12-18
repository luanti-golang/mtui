package web

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"mtui/bridge"
	"mtui/types"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// MCP tools to read and write WorldEdit schematics (.we), see plans/worldedit_mcp.md
//
// The schematic content is passed inline, nothing is read from or written to <world>/schems.
// Content sent by a client is checked with checkSchematic before it reaches the engine,
// because WorldEdit runs parts of it as lua code.

const (
	worldeditMaxAxis    = 64         // max nodes per axis, for reading and writing
	worldeditMaxBytes   = 256 * 1024 // max schematic size
	worldeditMaxCoord   = 31000      // map limit
	worldeditLuaTimeout = 20 * time.Second
)

type mcpPos struct {
	X int `json:"x"`
	Y int `json:"y"`
	Z int `json:"z"`
}

func (p mcpPos) String() string {
	return fmt.Sprintf("(%d,%d,%d)", p.X, p.Y, p.Z)
}

func (p mcpPos) lua() string {
	return fmt.Sprintf("vector.new(%d, %d, %d)", p.X, p.Y, p.Z)
}

// position as returned by the engine (lua numbers may come back as floats)
type luaPos struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	Z float64 `json:"z"`
}

func (p *luaPos) pos() *mcpPos {
	if p == nil {
		return nil
	}
	return &mcpPos{X: int(math.Round(p.X)), Y: int(math.Round(p.Y)), Z: int(math.Round(p.Z))}
}

func checkCoord(name string, p mcpPos) error {
	for _, v := range []int{p.X, p.Y, p.Z} {
		if v < -worldeditMaxCoord || v > worldeditMaxCoord {
			return fmt.Errorf("'%s' %s is outside of the map, coordinates must be within ±%d", name, p, worldeditMaxCoord)
		}
	}
	return nil
}

// checks the coordinates and the size of the region, returns the sorted corners
func checkRegion(pos1, pos2 mcpPos) (mcpPos, mcpPos, error) {
	if err := checkCoord("pos1", pos1); err != nil {
		return pos1, pos2, err
	}
	if err := checkCoord("pos2", pos2); err != nil {
		return pos1, pos2, err
	}
	lo := mcpPos{X: min(pos1.X, pos2.X), Y: min(pos1.Y, pos2.Y), Z: min(pos1.Z, pos2.Z)}
	hi := mcpPos{X: max(pos1.X, pos2.X), Y: max(pos1.Y, pos2.Y), Z: max(pos1.Z, pos2.Z)}
	for _, a := range []struct {
		name     string
		min, max int
	}{{"x", lo.X, hi.X}, {"y", lo.Y, hi.Y}, {"z", lo.Z, hi.Z}} {
		if size := a.max - a.min + 1; size > worldeditMaxAxis {
			return lo, hi, fmt.Errorf("the region is %d nodes along the %s axis, the limit is %d: split it into smaller regions", size, a.name, worldeditMaxAxis)
		}
	}
	return lo, hi, nil
}

var luaKeywords = map[string]bool{
	"and": true, "break": true, "do": true, "else": true, "elseif": true, "end": true,
	"for": true, "function": true, "goto": true, "if": true, "in": true, "not": true,
	"or": true, "repeat": true, "then": true, "until": true, "while": true,
}

func isLuaIdentStart(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func isDigit(c byte) bool {
	return c >= '0' && c <= '9'
}

// checkSchematic ensures that the content is plain data: a version 5 schematic
// without loops, functions, calls, comments or string operations.
// WorldEdit runs parts of the content as lua (in a restricted environment) on LuaJIT,
// a crafted schematic could otherwise hang the server.
func checkSchematic(content string) error {
	const header = "5:"
	if !strings.HasPrefix(content, header) {
		return errors.New("expected a WorldEdit schematic in the current format, starting with '5:'")
	}
	s := content[len(header):]
	for i := 0; i < len(s); {
		c := s[i]
		pos := i + len(header)
		switch {
		case c == '"':
			j := i + 1
			for ; j < len(s) && s[j] != '"'; j++ {
				if s[j] == '\\' {
					j++
				}
			}
			if j >= len(s) {
				return fmt.Errorf("unterminated string at offset %d", pos)
			}
			i = j + 1
		case isLuaIdentStart(c):
			j := i + 1
			for j < len(s) && (isLuaIdentStart(s[j]) || isDigit(s[j])) {
				j++
			}
			if word := s[i:j]; luaKeywords[word] {
				return fmt.Errorf("lua keyword '%s' at offset %d is not allowed in a schematic", word, pos)
			}
			i = j
		case isDigit(c), c == ' ', c == '\t', c == '\n', c == '\r', c == '\v', c == '\f':
			i++
		case strings.IndexByte("{}[]=,;.+-", c) >= 0:
			next := byte(0)
			if i+1 < len(s) {
				next = s[i+1]
			}
			switch {
			case c == '-' && next == '-':
				return fmt.Errorf("comments are not allowed in a schematic (offset %d)", pos)
			case c == '.' && next == '.':
				return fmt.Errorf("'..' is not allowed in a schematic (offset %d)", pos)
			case c == '[' && (next == '[' || next == '='):
				return fmt.Errorf("long strings are not allowed in a schematic (offset %d)", pos)
			}
			i++
		default:
			return fmt.Errorf("unexpected character %q at offset %d, only double-quoted strings and plain table data are allowed", c, pos)
		}
	}
	return nil
}

// escapeInvalidUTF8 rewrites bytes that aren't valid UTF-8 as lua "\ddd" escapes.
// They only occur inside strings (binary metadata), so the text loads back identically.
func escapeInvalidUTF8(data []byte) string {
	var sb strings.Builder
	sb.Grow(len(data))
	for len(data) > 0 {
		r, size := utf8.DecodeRune(data)
		if r == utf8.RuneError && size <= 1 {
			fmt.Fprintf(&sb, "\\%03d", data[0])
			data = data[1:]
			continue
		}
		sb.Write(data[:size])
		data = data[size:]
	}
	return sb.String()
}

// lua helpers shared by the worldedit tools, the body runs in a function and
// returns a table or raises an error (with level 0) that is returned as { error = msg }
const worldeditLuaTemplate = `
local ok, res = pcall(function()
	if type(worldedit) ~= "table" or not minetest.get_modpath("worldedit") then
		error("the worldedit mod is not installed", 0)
	end

	-- worldedit.serialize silently leaves out ungenerated parts, fail instead
	local function check_generated(pos1, pos2)
		minetest.load_area(pos1, pos2)
		for x = math.floor(pos1.x / 16), math.floor(pos2.x / 16) do
		for y = math.floor(pos1.y / 16), math.floor(pos2.y / 16) do
		for z = math.floor(pos1.z / 16), math.floor(pos2.z / 16) do
			local p = {
				x = math.max(x * 16, pos1.x),
				y = math.max(y * 16, pos1.y),
				z = math.max(z * 16, pos1.z)
			}
			-- blocks that aren't generated are either not loaded (nil) or filled with "ignore"
			local node = minetest.get_node_or_nil(p)
			if not node or node.name == "ignore" then
				error("the area is not completely generated (at " .. minetest.pos_to_string(p) ..
					"), visit it ingame first", 0)
			end
		end
		end
		end
	end

	%s
end)
if not ok then
	return { error = tostring(res) }
end
return res
`

// worldeditLua runs the body in the engine and decodes the result into out
func (api *Api) worldeditLua(body string, out any) error {
	res, err := api.executeLuaResultTimeout(fmt.Sprintf(worldeditLuaTemplate, body), worldeditLuaTimeout)
	if err != nil {
		return err
	}
	raw, _ := res.(json.RawMessage)
	if len(raw) == 0 {
		return errors.New("empty response from the engine")
	}
	e := struct {
		Error string `json:"error"`
	}{}
	if json.Unmarshal(raw, &e) == nil && e.Error != "" {
		return errors.New(e.Error)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("unexpected response from the engine: %v", err)
	}
	return nil
}

// tool inputs

type mcpRegionInput struct {
	Pos1 mcpPos `json:"pos1" jsonschema:"first corner of the region"`
	Pos2 mcpPos `json:"pos2" jsonschema:"opposite corner of the region (inclusive)"`
}

type mcpWriteSchematicInput struct {
	Origin  mcpPos `json:"origin" jsonschema:"position of the schematic's (0,0,0) corner"`
	Content string `json:"content" jsonschema:"the schematic (.we text, version 5: starting with '5:'), as returned by read_schematic"`
	DryRun  bool   `json:"dry_run,omitempty" jsonschema:"only check the schematic and report the affected region, write nothing"`
}

// tool outputs

type mcpWorldeditPos struct {
	Pos1 *mcpPos `json:"pos1"`
	Pos2 *mcpPos `json:"pos2"`
}

type mcpWriteSchematicResult struct {
	Pos1         *mcpPos   `json:"pos1"`
	Pos2         *mcpPos   `json:"pos2"`
	Count        int       `json:"count"`
	UnknownNodes *[]string `json:"unknown_nodes,omitempty"`
	Written      bool      `json:"written"`
}

func (api *Api) registerMCPWorldeditTools(s *mcp.Server, claims *types.Claims) {
	guard := mcpGuard{Priv: types.PRIV_WORLDEDIT}
	limits := fmt.Sprintf("Limits: at most %d nodes per axis, at most %d KiB of schematic text (roughly 5000 non-air nodes, "+
		"dense regions reach this well before %dx%dx%d), coordinates within ±%d. Split larger regions into several calls.",
		worldeditMaxAxis, worldeditMaxBytes/1024, worldeditMaxAxis, worldeditMaxAxis, worldeditMaxAxis, worldeditMaxCoord)

	addMCPTool(api, s, claims, guard, &mcp.Tool{
		Name: "get_worldedit_pos",
		Description: "Your current ingame WorldEdit selection (pos1 and pos2, null if not set). " +
			"Both can be passed to read_schematic, pos1 also as the origin for write_schematic.",
		Annotations: mcpReadOnly,
	}, func(ctx context.Context, c *types.Claims, in mcpEmpty) (any, error) {
		res := struct {
			Pos1 *luaPos `json:"pos1"`
			Pos2 *luaPos `json:"pos2"`
		}{}
		err := api.worldeditLua(fmt.Sprintf(`
			if type(worldedit.pos1) ~= "table" or type(worldedit.pos2) ~= "table" then
				error("the worldedit_commands mod is not installed", 0)
			end
			local name = %s
			local p1, p2 = worldedit.pos1[name], worldedit.pos2[name]
			return { pos1 = p1 and vector.round(p1), pos2 = p2 and vector.round(p2) }
		`, bridge.QuoteLuaString(c.Username)), &res)
		if err != nil {
			return nil, err
		}
		return &mcpWorldeditPos{Pos1: res.Pos1.pos(), Pos2: res.Pos2.pos()}, nil
	})

	addMCPTool(api, s, claims, guard, &mcp.Tool{
		Name: "read_schematic",
		Description: "Reads a region of the world (both corners inclusive) as a WorldEdit schematic (.we). " +
			"Returns two text blocks: a JSON summary (pos1, pos2, count of non-air nodes, bytes) and the raw schematic text, " +
			"positions in it are relative to pos1 (the low corner). The area has to be generated. " + limits,
		Annotations: mcpReadOnly,
	}, func(ctx context.Context, c *types.Claims, in mcpRegionInput) (any, error) {
		pos1, pos2, err := checkRegion(in.Pos1, in.Pos2)
		if err != nil {
			return nil, err
		}
		res := struct {
			Data  string  `json:"data"`
			Count float64 `json:"count"`
		}{}
		err = api.worldeditLua(fmt.Sprintf(`
			local pos1, pos2 = %s, %s
			check_generated(pos1, pos2)
			local data, count = worldedit.serialize(pos1, pos2)
			if #data > %d then
				error("the schematic has " .. #data .. " bytes, more than the limit of %d. " ..
					"Dense regions reach it well below %d nodes per axis, read a smaller region", 0)
			end
			return { data = minetest.encode_base64(data), count = count }
		`, pos1.lua(), pos2.lua(), worldeditMaxBytes, worldeditMaxBytes, worldeditMaxAxis), &res)
		if err != nil {
			return nil, err
		}
		// minetest.encode_base64 leaves out the padding
		data, err := base64.RawStdEncoding.DecodeString(strings.TrimRight(res.Data, "="))
		if err != nil {
			return nil, fmt.Errorf("decode schematic: %v", err)
		}
		text := escapeInvalidUTF8(data)
		if len(text) > worldeditMaxBytes {
			return nil, fmt.Errorf("the schematic has %d bytes, more than the limit of %d. Read a smaller region", len(text), worldeditMaxBytes)
		}

		api.app.CreateUILogEntry(&types.Log{
			Username: c.Username,
			Event:    "worldedit",
			Message:  fmt.Sprintf("User '%s' reads a schematic from %s to %s over mcp", c.Username, pos1, pos2),
		}, nil)

		summary, err := json.Marshal(map[string]any{
			"pos1":  pos1,
			"pos2":  pos2,
			"count": int(res.Count),
			"bytes": len(text),
		})
		if err != nil {
			return nil, err
		}
		return &mcp.CallToolResult{Content: []mcp.Content{
			&mcp.TextContent{Text: string(summary)},
			&mcp.TextContent{Text: text},
		}}, nil
	})

	addMCPTool(api, s, claims, guard, &mcp.Tool{
		Name: "write_schematic",
		Description: "Places a WorldEdit schematic (.we text) into the world with its (0,0,0) corner at origin. " +
			"Air is not part of a schematic: existing nodes stay where the schematic has gaps. " +
			"Writing can't be undone and ignores area protection, use dry_run first to see the affected region and unknown nodes. " +
			"The area has to be generated. Returns pos1, pos2, the node count, unknown_nodes (node names not registered on the server, they are skipped) " +
			"and whether it was written. " + limits,
		Annotations: mcpWrite(true, true, false),
	}, func(ctx context.Context, c *types.Claims, in mcpWriteSchematicInput) (any, error) {
		if err := checkCoord("origin", in.Origin); err != nil {
			return nil, err
		}
		if len(in.Content) > worldeditMaxBytes {
			return nil, fmt.Errorf("the schematic has %d bytes, more than the limit of %d. Split it into smaller schematics", len(in.Content), worldeditMaxBytes)
		}
		if err := checkSchematic(in.Content); err != nil {
			return nil, fmt.Errorf("invalid schematic: %v", err)
		}

		res := struct {
			Pos1           *luaPos  `json:"pos1"`
			Pos2           *luaPos  `json:"pos2"`
			Count          float64  `json:"count"`
			UnknownNodes   []string `json:"unknown_nodes"`
			UnknownChecked bool     `json:"unknown_checked"`
			Written        bool     `json:"written"`
		}{}
		err := api.worldeditLua(fmt.Sprintf(`
			local origin = %s
			local data = %s
			local dry_run = %t
			local max_axis, max_coord = %d, %d

			-- bounds and count, collect unknown node names from the parsed node list
			local unknown, checked
			local allocate_with_nodes = worldedit.allocate_with_nodes
			if type(allocate_with_nodes) == "function" then
				checked = true
				worldedit.allocate_with_nodes = function(o, nodes)
					local seen = {}
					unknown = {}
					for _, entry in ipairs(nodes) do
						local name = type(entry) == "table" and entry.name
						if type(name) == "string" and not seen[name] and not minetest.registered_nodes[name] then
							seen[name] = true
							table.insert(unknown, name)
						end
					end
					return allocate_with_nodes(o, nodes)
				end
			end
			local ok, pos1, pos2, count = pcall(worldedit.allocate, origin, data)
			worldedit.allocate_with_nodes = allocate_with_nodes
			if not ok then
				error("could not load the schematic: " .. tostring(pos1), 0)
			end
			if not pos1 then
				error("could not load the schematic, or it contains no nodes", 0)
			end

			for _, axis in ipairs({"x", "y", "z"}) do
				local a, b = pos1[axis], pos2[axis]
				-- written as "not <=" to catch nan
				if not (math.abs(a) <= max_coord and math.abs(b) <= max_coord) then
					error("the schematic at this origin reaches outside of the map (" .. axis .. " axis)", 0)
				end
				local size = b - a + 1
				if not (size <= max_axis) then
					error("the schematic is " .. size .. " nodes along the " .. axis .. " axis, the limit is " ..
						max_axis .. ": split it into smaller schematics", 0)
				end
			end

			check_generated(pos1, pos2)

			if not dry_run then
				if not worldedit.deserialize(origin, data) then
					error("could not load the schematic", 0)
				end
			end

			if unknown then
				table.sort(unknown)
			end
			return {
				pos1 = pos1,
				pos2 = pos2,
				count = count,
				unknown_nodes = unknown,
				unknown_checked = checked,
				written = not dry_run
			}
		`, in.Origin.lua(), bridge.QuoteLuaString(in.Content), in.DryRun, worldeditMaxAxis, worldeditMaxCoord), &res)
		if errors.Is(err, bridge.ErrTimeout) {
			if in.DryRun {
				return nil, fmt.Errorf("the engine did not answer within %s", worldeditLuaTimeout)
			}
			return nil, fmt.Errorf("the engine did not answer within %s, the schematic may still have been written", worldeditLuaTimeout)
		}
		if err != nil {
			return nil, err
		}

		out := &mcpWriteSchematicResult{
			Pos1:    res.Pos1.pos(),
			Pos2:    res.Pos2.pos(),
			Count:   int(res.Count),
			Written: res.Written,
		}
		if res.UnknownChecked {
			unknown := res.UnknownNodes
			if unknown == nil {
				unknown = []string{}
			}
			out.UnknownNodes = &unknown
		}

		if out.Written {
			api.app.CreateUILogEntry(&types.Log{
				Username: c.Username,
				Event:    "worldedit",
				Message: fmt.Sprintf("User '%s' writes a schematic with %d nodes at %s (to %s) over mcp",
					c.Username, out.Count, out.Pos1, out.Pos2),
			}, nil)
		}
		return out, nil
	})
}
