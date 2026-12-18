package web

import (
	"context"
	"fmt"
	"mtui/bridge"
	"mtui/types"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// get_pointed_node: the node a player points at, recomputed on the server.
// The server doesn't keep track of it (only the client does), so this casts a ray
// from the player's eye along the look direction, as far as the wielded item reaches,
// the same way the client does (src/client/game.cpp, src/tool.cpp: getToolRange)

const pointedLua = `
	local name = %s
	local player = minetest.get_player_by_name(name)
	if not player then
		error("player '" .. name .. "' is not online", 0)
	end

	-- effective tool: the selected item, or the hand item if the slot is empty
	local inv = player:get_inventory()
	local selected = player:get_wielded_item()
	local hand = ItemStack("")
	if inv and inv:get_size("hand") > 0 then
		hand = inv:get_stack("hand", 1)
	end
	local tool = selected:is_empty() and hand or selected

	-- range: item meta "range", item definition, then the hand, default 4
	local function item_range(stack)
		local r = stack:get_meta():get_string("range")
		if r ~= "" then
			return tonumber(r) or -1
		end
		local def = minetest.registered_items[stack:get_name()]
		return def and def.range or -1
	end
	local range = item_range(tool)
	if range < 0 then
		local hand_range = item_range(hand)
		range = hand_range >= 0 and hand_range or 4
	end

	-- eye position in first person view, the eye offset is in tenths of a node and turns with the player
	local eye = vector.add(player:get_pos(), vector.new(0, player:get_properties().eye_height, 0))
	local offset = player:get_eye_offset()
	if offset then
		eye = vector.add(eye, vector.rotate(vector.divide(offset, 10), vector.new(0, player:get_look_horizontal(), 0)))
	end
	local dir = player:get_look_dir()

	local def = minetest.registered_items[tool:get_name()] or {}
	local ray = minetest.raycast(eye, vector.add(eye, vector.multiply(dir, range)), false,
		def.liquids_pointable or false, def.pointabilities)

	local result = { range = range, item = tool:get_name() }
	for pointed in ray do
		if pointed.type == "node" then
			local node = minetest.get_node(pointed.under)
			local node_def = minetest.registered_nodes[node.name]
			result.pos = pointed.under
			result.above = pointed.above
			result.node = node
			-- resolve translation escapes, plain text for the client
			result.description = minetest.get_translated_string("en", node_def and node_def.description or "")
			result.distance = vector.distance(eye, pointed.intersection_point)
			break
		end
	end
	return result
`

type mcpPointedInput struct {
	Name string `json:"name,omitempty" jsonschema:"player name, default: your own player. Other players need the 'ban' priv"`
}

type mcpPointedNode struct {
	Name   string `json:"name"`
	Param1 int    `json:"param1"`
	Param2 int    `json:"param2"`
}

type mcpPointedResult struct {
	Player      string          `json:"player"`
	Pos         *mcpPos         `json:"pos"`
	Above       *mcpPos         `json:"above,omitempty"`
	Node        *mcpPointedNode `json:"node,omitempty"`
	Description string          `json:"description,omitempty"`
	Distance    float64         `json:"distance,omitempty"`
	Range       float64         `json:"range"`
	Item        string          `json:"item"`
}

func (api *Api) registerMCPPointedTools(s *mcp.Server, claims *types.Claims) {
	addMCPTool(api, s, claims, mcpGuard{Priv: types.PRIV_INTERACT}, &mcp.Tool{
		Name: "get_pointed_node",
		Description: "The node an online player points at (the node under the crosshair): 'pos' is the node, 'above' the neighbouring position " +
			"on the pointed face (where a placed node would go), with node name, param1/param2, description and distance. " +
			"'pos' is null if nothing is in reach of the wielded item ('range', 'item'). " +
			"Recomputed on the server from the last known look direction in first person view, " +
			"near the edge of a node the result can be off by one position.",
		Annotations: mcpReadOnly,
	}, func(ctx context.Context, c *types.Claims, in mcpPointedInput) (any, error) {
		name := in.Name
		if name == "" {
			name = c.Username
		}
		if name != c.Username && !c.HasPriv(types.PRIV_BAN) {
			return nil, fmt.Errorf("forbidden, other players need the '%s' priv", types.PRIV_BAN)
		}

		res := struct {
			Pos   *luaPos `json:"pos"`
			Above *luaPos `json:"above"`
			Node  *struct {
				Name   string  `json:"name"`
				Param1 float64 `json:"param1"`
				Param2 float64 `json:"param2"`
			} `json:"node"`
			Description string  `json:"description"`
			Distance    float64 `json:"distance"`
			Range       float64 `json:"range"`
			Item        string  `json:"item"`
		}{}
		if err := api.luaCall(fmt.Sprintf(pointedLua, bridge.QuoteLuaString(name)), 5*time.Second, &res); err != nil {
			return nil, err
		}

		out := &mcpPointedResult{
			Player: name,
			Pos:    res.Pos.pos(),
			Range:  res.Range,
			Item:   res.Item,
		}
		if out.Pos != nil {
			out.Above = res.Above.pos()
			out.Description = res.Description
			out.Distance = res.Distance
			if res.Node != nil {
				out.Node = &mcpPointedNode{Name: res.Node.Name, Param1: int(res.Node.Param1), Param2: int(res.Node.Param2)}
			}
		}
		return out, nil
	})
}
