import { fill_rect, hex_to_color } from "./pixels.js";

// faces of an unfolded box with the texture origin (u, v) and the size w * h * d
// "left" and "right" are from the view of the character
function box(part, u, v, w, h, d, sides = {}) {
    return [
        ["top", u + d, v, w, d],
        ["bottom", u + d + w, v, w, d],
        [sides.right || "right", u, v + d, d, h],
        ["front", u + d, v + d, w, h],
        [sides.left || "left", u + d + w, v + d, d, h],
        ["back", u + d + w + d, v + d, w, h]
    ].map(([face, x, y, w, h]) => ({ part, face, name: `${part}, ${face}`, x, y, w, h }));
}

// both limbs use the same, mirrored texture in the 64x32 format
const SHARED = { right: "outer side", left: "inner side" };

const REGIONS_32 = [
    ...box("Head", 0, 0, 8, 8, 8),
    ...box("Hat", 32, 0, 8, 8, 8),
    ...box("Both legs", 0, 16, 4, 12, 4, SHARED),
    ...box("Body", 16, 16, 8, 12, 4),
    ...box("Both arms", 40, 16, 4, 12, 4, SHARED)
];

const REGIONS_64 = [
    ...box("Head", 0, 0, 8, 8, 8),
    ...box("Hat", 32, 0, 8, 8, 8),
    ...box("Right leg", 0, 16, 4, 12, 4),
    ...box("Body", 16, 16, 8, 12, 4),
    ...box("Right arm", 40, 16, 4, 12, 4),
    ...box("Right leg overlay", 0, 32, 4, 12, 4),
    ...box("Body overlay", 16, 32, 8, 12, 4),
    ...box("Right arm overlay", 40, 32, 4, 12, 4),
    ...box("Left leg overlay", 0, 48, 4, 12, 4),
    ...box("Left leg", 16, 48, 4, 12, 4),
    ...box("Left arm", 32, 48, 4, 12, 4),
    ...box("Left arm overlay", 48, 48, 4, 12, 4)
];

// returns the regions for the given image height (32 or 64)
export const get_regions = height => height == 64 ? REGIONS_64 : REGIONS_32;

const SKIN = hex_to_color("#d9a47a");
const HAIR = hex_to_color("#4a2f1b");
const SHIRT = hex_to_color("#3b7dbd");
const TROUSERS = hex_to_color("#3a3f5c");

const PART_COLORS = {
    "Head": SKIN,
    "Body": SHIRT,
    "Right arm": SKIN,
    "Left arm": SKIN,
    "Right leg": TROUSERS,
    "Left leg": TROUSERS
};

// draws a simple character onto an empty 64x64 image, as a starting point for new skins
export function draw_default_skin(image) {
    REGIONS_64.filter(r => PART_COLORS[r.part]).forEach(r => {
        fill_rect(image, r, PART_COLORS[r.part]);
        if (r.part == "Head" && r.face != "bottom") {
            const h = { top: 8, front: 2, back: 6 }[r.face] || 4;
            fill_rect(image, { ...r, h }, HAIR);
        }
    });
    // eyes
    fill_rect(image, { x: 10, y: 12, w: 1, h: 1 }, HAIR);
    fill_rect(image, { x: 13, y: 12, w: 1, h: 1 }, HAIR);
}
