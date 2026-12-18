package web

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestCheckSchematic(t *testing.T) {
	for _, content := range []string{
		`5:return {{["x"] = 0, ["y"] = 0, ["z"] = 0, ["name"] = "default:stone"}}`,
		`5:return {{x = 0, y = -1, z = 2.5, name = "default:dirt", param2 = 3}, {x = 1e3, y = 0x10, z = 0, name = "air"}}`,
		"5:local _={};_[1]={[\"main\"] = {\"default:apple 5\", \"\"}};return {{x=0,y=0,z=0,name=\"default:chest\",meta={inventory=_[1],fields={}}}}",
		// escaped quotes and code-like text inside strings
		`5:return {{x=0,y=0,z=0,name="default:sign_wall_wood",meta={fields={text="say \"hi\" -- while true do end .. [[x]] 'q' \\"}}}}`,
		"5:return {{x=0,y=0,z=0,name=\"a\",meta={fields={f=\"line\\\nbreak\"}}}}",
		"5:return {{x = 0, y = 0, z = 0, name = \"default:stone\", param1 = nil, param2 = true}}",
		"5:return {}",
		`5:return {{x=0,y=0,z=0,name="x",meta={fields={v="\200\001"}}}}`,
	} {
		assert.NoError(t, checkSchematic(content), content)
	}

	for _, content := range []string{
		``,
		`return {}`,
		`4:return {}`,
		`5,extra:return {}`,
		`5:while true do end`,
		`5:return {x = function() end}`,
		`5:return {x = repeat_it(1)}`,
		`5:return {name = "a" .. "b"}`,
		`5:return {} -- comment`,
		`5:return {name = [[long]]}`,
		`5:return {name = [==[long]==]}`,
		`5:return {name = 'single'}`,
		`5:return {name = "unterminated}`,
		`5:return {name = "escaped end\"}`,
		`5:return {x = #t}`,
		`5:return {x = a:b}`,
		`5:return {x = 1 and 2}`,
		`5:return {x = not nil}`,
		`5:for i=1,10 do end`,
		`5:return {x = print("x")}`,
		"5:return {}\x00",
	} {
		assert.Error(t, checkSchematic(content), content)
	}
}

func TestEscapeInvalidUTF8(t *testing.T) {
	assert.Equal(t, `plain "text" ä`, escapeInvalidUTF8([]byte(`plain "text" ä`)))
	assert.Equal(t, `a\128\255b\001c`, escapeInvalidUTF8([]byte("a\x80\xffb\\001c")))
	// a truncated multibyte sequence followed by a digit keeps its three-digit escape
	assert.Equal(t, `\195`+"5", escapeInvalidUTF8([]byte("\xc35")))
}

func TestCheckRegion(t *testing.T) {
	lo, hi, err := checkRegion(mcpPos{X: 63, Y: 0, Z: 5}, mcpPos{X: 0, Y: 0, Z: 0})
	assert.NoError(t, err)
	assert.Equal(t, mcpPos{X: 0, Y: 0, Z: 0}, lo)
	assert.Equal(t, mcpPos{X: 63, Y: 0, Z: 5}, hi)

	_, _, err = checkRegion(mcpPos{X: 64}, mcpPos{X: 0})
	assert.ErrorContains(t, err, "65 nodes along the x axis")
	_, _, err = checkRegion(mcpPos{Z: -10}, mcpPos{Z: 54})
	assert.ErrorContains(t, err, "z axis")
	_, _, err = checkRegion(mcpPos{Y: 31001}, mcpPos{Y: 31000})
	assert.ErrorContains(t, err, "outside of the map")
}
