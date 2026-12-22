import test from "node:test";
import assert from "node:assert/strict";
import { TRANSPARENT, get_pixel, set_pixel, draw_line, flood_fill, hex_to_color, color_to_hex } from "./pixels.js";
import { get_regions, draw_default_skin } from "./skin_regions.js";

const RED = [255, 0, 0, 255];
const create = (width, height) => ({ width, height, data: new Uint8ClampedArray(width * height * 4) });

// all non-transparent pixels as "x,y"
function painted(image) {
    const list = [];
    for (let y = 0; y < image.height; y++) {
        for (let x = 0; x < image.width; x++) {
            if (get_pixel(image, x, y)[3] > 0) {
                list.push(`${x},${y}`);
            }
        }
    }
    return list;
}

test("set_pixel ignores positions outside of the image and the clip region", () => {
    const image = create(4, 4);
    set_pixel(image, -1, 1, RED);
    set_pixel(image, 4, 1, RED);
    set_pixel(image, 0, 4, RED);
    set_pixel(image, 0, 0, RED, { x: 1, y: 1, w: 2, h: 2 });
    assert.deepEqual(painted(image), []);
    set_pixel(image, 2, 2, RED, { x: 1, y: 1, w: 2, h: 2 });
    assert.deepEqual(painted(image), ["2,2"]);
});

test("draw_line has no gaps in any direction", () => {
    for (const [x, y] of [[8, 3], [3, 8], [0, 0], [4, 0], [0, 6], [8, 8], [4, 4]]) {
        const image = create(9, 9);
        draw_line(image, 4, 4, x, y, RED);
        const length = Math.max(Math.abs(x - 4), Math.abs(y - 4)) + 1;
        assert.equal(painted(image).length, length);
        assert.deepEqual(get_pixel(image, 4, 4), RED);
        assert.deepEqual(get_pixel(image, x, y), RED);
    }
});

test("draw_line is clipped", () => {
    const image = create(8, 1);
    draw_line(image, -3, 0, 12, 0, RED, { x: 2, y: 0, w: 3, h: 1 });
    assert.deepEqual(painted(image), ["2,0", "3,0", "4,0"]);
});

test("flood_fill stops at other colors and the clip region", () => {
    const image = create(5, 5);
    draw_line(image, 2, 0, 2, 4, RED);
    flood_fill(image, 0, 0, [0, 0, 255, 255]);
    assert.equal(painted(image).length, 15);
    flood_fill(image, 4, 4, RED, { x: 3, y: 3, w: 2, h: 2 });
    assert.equal(painted(image).length, 19);
    // same color, nothing to do
    flood_fill(image, 2, 0, RED);
    assert.equal(painted(image).length, 19);
    // the line and the connected 2x2 area
    flood_fill(image, 2, 0, TRANSPARENT);
    assert.equal(painted(image).length, 10);
});

test("color conversion", () => {
    assert.deepEqual(hex_to_color("#0a80ff"), [10, 128, 255, 255]);
    assert.equal(color_to_hex([10, 128, 255, 255]), "#0a80ff");
});

test("skin regions are inside of the image and don't overlap", () => {
    for (const height of [32, 64]) {
        const used = new Set();
        for (const r of get_regions(height)) {
            for (let y = r.y; y < r.y + r.h; y++) {
                for (let x = r.x; x < r.x + r.w; x++) {
                    assert.ok(x < 64 && y < height, `${r.name} is outside of the image`);
                    assert.ok(!used.has(`${x},${y}`), `${r.name} overlaps`);
                    used.add(`${x},${y}`);
                }
            }
        }
    }
});

test("default skin covers all non-overlay regions", () => {
    const image = create(64, 64);
    draw_default_skin(image);
    for (const r of get_regions(64)) {
        const opaque = r.part != "Hat" && !r.part.endsWith("overlay");
        assert.equal(get_pixel(image, r.x, r.y)[3] == 255, opaque, r.name);
        assert.equal(get_pixel(image, r.x + r.w - 1, r.y + r.h - 1)[3] == 255, opaque, r.name);
    }
});
