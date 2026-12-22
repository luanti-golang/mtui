// pixel operations on ImageData-like objects ({ width, height, data }), without any DOM access
// colors are [r, g, b, a] arrays, regions are { x, y, w, h } objects

export const TRANSPARENT = [0, 0, 0, 0];

export const contains = (region, x, y) =>
    x >= region.x && y >= region.y && x < region.x + region.w && y < region.y + region.h;

const bounds = image => ({ x: 0, y: 0, w: image.width, h: image.height });

export function get_pixel(image, x, y) {
    const i = (y * image.width + x) * 4;
    return Array.from(image.data.slice(i, i + 4));
}

// pixels outside of the image or the optional clip region are ignored
export function set_pixel(image, x, y, color, clip) {
    if (!contains(bounds(image), x, y) || (clip && !contains(clip, x, y))) {
        return;
    }
    image.data.set(color, (y * image.width + x) * 4);
}

// draws a line without gaps (bresenham), including both end points
export function draw_line(image, x0, y0, x1, y1, color, clip) {
    const dx = Math.abs(x1 - x0);
    const dy = -Math.abs(y1 - y0);
    const sx = x0 < x1 ? 1 : -1;
    const sy = y0 < y1 ? 1 : -1;
    let err = dx + dy;
    for (;;) {
        set_pixel(image, x0, y0, color, clip);
        if (x0 == x1 && y0 == y1) {
            return;
        }
        const e2 = 2 * err;
        if (e2 >= dy) {
            err += dy;
            x0 += sx;
        }
        if (e2 <= dx) {
            err += dx;
            y0 += sy;
        }
    }
}

export function fill_rect(image, region, color) {
    for (let y = region.y; y < region.y + region.h; y++) {
        for (let x = region.x; x < region.x + region.w; x++) {
            set_pixel(image, x, y, color);
        }
    }
}

const same_color = (a, b) => (a[3] == 0 && b[3] == 0) || a.every((v, i) => v == b[i]);

// replaces the connected area with the same color, optionally limited to the clip region
export function flood_fill(image, x, y, color, clip) {
    const inside = (px, py) => contains(bounds(image), px, py) && (!clip || contains(clip, px, py));
    if (!inside(x, y)) {
        return;
    }
    const target = get_pixel(image, x, y);
    if (same_color(target, color)) {
        return;
    }
    const stack = [[x, y]];
    while (stack.length > 0) {
        const [px, py] = stack.pop();
        if (!inside(px, py) || !same_color(get_pixel(image, px, py), target)) {
            continue;
        }
        set_pixel(image, px, py, color);
        stack.push([px + 1, py], [px - 1, py], [px, py + 1], [px, py - 1]);
    }
}

export const same_data = (a, b) => a.length == b.length && a.every((v, i) => v == b[i]);

// "#rrggbb" to an opaque color
export const hex_to_color = hex => [1, 3, 5].map(i => parseInt(hex.slice(i, i + 2), 16)).concat(255);

export const color_to_hex = color =>
    "#" + color.slice(0, 3).map(v => v.toString(16).padStart(2, "0")).join("");
