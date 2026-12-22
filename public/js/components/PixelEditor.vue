<script>
import {
    TRANSPARENT,
    contains,
    get_pixel,
    draw_line,
    flood_fill,
    same_data,
    hex_to_color,
    color_to_hex
} from "../util/pixels.js";

const MAX_UNDO = 100;

const TOOLS = [
    { id: "pencil", name: "Pencil", icon: "pencil" },
    { id: "eraser", name: "Eraser", icon: "eraser" },
    { id: "fill", name: "Fill", icon: "fill-drip" },
    { id: "picker", name: "Pick color", icon: "eye-dropper" }
];

const PALETTE = [
    "#000000", "#555555", "#aaaaaa", "#ffffff",
    "#7a1f1f", "#d63b3b", "#e8842c", "#f2d13c",
    "#2f6b2f", "#6cc04a", "#2a8c8c", "#3b7dbd",
    "#28357a", "#7b3fa0", "#e58fb5", "#4a2f1b",
    "#8a5a33", "#b97a50", "#d9a47a", "#f2cfae"
];

// edits the pixels of the given ImageData object in-place, emits "change" on every modification
export default {
    props: {
        image: { type: Object, required: true },
        // named areas: { name, x, y, w, h }
        regions: { type: Array, default: () => [] }
    },
    emits: ["change"],
    data: function() {
        return {
            TOOLS,
            PALETTE,
            tool: "pencil",
            color: "#d63b3b",
            show_grid: true,
            lock_region: true,
            hover: null,
            undo_count: 0,
            redo_count: 0
        };
    },
    created: function() {
        // not reactive: pixel snapshots and the stroke in progress
        this.undo_stack = [];
        this.redo_stack = [];
        this.stroke = null;
    },
    mounted: function() {
        this.draw();
    },
    computed: {
        grid_path: function() {
            let path = "";
            for (let x = 1; x < this.image.width; x++) {
                path += `M${x} 0V${this.image.height}`;
            }
            for (let y = 1; y < this.image.height; y++) {
                path += `M0 ${y}H${this.image.width}`;
            }
            return path;
        },
        hover_region: function() {
            return this.hover ? this.region_at(this.hover.x, this.hover.y) : null;
        },
        hover_text: function() {
            if (!this.hover) {
                return "Move over the image to see which part it belongs to";
            }
            const name = this.hover_region ? this.hover_region.name : "Unused area";
            return `${name} (${this.hover.x}, ${this.hover.y})`;
        }
    },
    methods: {
        draw: function() {
            this.$refs.canvas.getContext("2d").putImageData(this.image, 0, 0);
        },
        changed: function() {
            this.draw();
            this.$emit("change");
        },
        region_at: function(x, y) {
            return this.regions.find(r => contains(r, x, y));
        },
        // pixel position of a pointer event, can be outside of the image while dragging
        get_position: function(e) {
            const rect = this.$refs.canvas.getBoundingClientRect();
            return {
                x: Math.floor((e.clientX - rect.left) / rect.width * this.image.width),
                y: Math.floor((e.clientY - rect.top) / rect.height * this.image.height)
            };
        },
        update_hover: function(pos) {
            const inside = contains({ x: 0, y: 0, w: this.image.width, h: this.image.height }, pos.x, pos.y);
            this.hover = inside ? pos : null;
        },
        pointerdown: function(e) {
            if (this.stroke || e.button != 0) {
                return;
            }
            const pos = this.get_position(e);
            this.update_hover(pos);
            if (!this.hover) {
                return;
            }
            if (this.tool == "picker") {
                const color = get_pixel(this.image, pos.x, pos.y);
                if (color[3] > 0) {
                    this.color = color_to_hex(color);
                    this.tool = "pencil";
                }
                return;
            }
            const clip = this.lock_region ? this.region_at(pos.x, pos.y) : null;
            if (this.lock_region && !clip) {
                // unused area
                return;
            }
            const before = this.image.data.slice();
            if (this.tool == "fill") {
                flood_fill(this.image, pos.x, pos.y, hex_to_color(this.color), clip);
                this.changed();
                this.add_undo(before);
                return;
            }
            e.target.setPointerCapture(e.pointerId);
            this.stroke = {
                pointer_id: e.pointerId,
                color: this.tool == "eraser" ? TRANSPARENT : hex_to_color(this.color),
                last: pos,
                clip,
                before
            };
            this.draw_to(pos);
        },
        pointermove: function(e) {
            if (!this.stroke) {
                this.update_hover(this.get_position(e));
                return;
            }
            if (e.pointerId != this.stroke.pointer_id) {
                return;
            }
            // the browser merges fast movements into a single event
            const events = e.getCoalescedEvents ? e.getCoalescedEvents() : [];
            (events.length > 0 ? events : [e]).forEach(ev => this.draw_to(this.get_position(ev)));
            this.update_hover(this.get_position(e));
        },
        // also called if the pointer is canceled or lost
        pointerup: function(e) {
            if (this.stroke && e.pointerId == this.stroke.pointer_id) {
                const before = this.stroke.before;
                this.stroke = null;
                this.add_undo(before);
            }
        },
        draw_to: function(pos) {
            const { last, color, clip } = this.stroke;
            draw_line(this.image, last.x, last.y, pos.x, pos.y, color, clip);
            this.stroke.last = pos;
            this.changed();
        },
        add_undo: function(before) {
            if (same_data(before, this.image.data)) {
                return;
            }
            this.undo_stack.push(before);
            if (this.undo_stack.length > MAX_UNDO) {
                this.undo_stack.shift();
            }
            this.redo_stack = [];
            this.update_counts();
        },
        restore: function(from, to) {
            if (this.stroke || from.length == 0) {
                return;
            }
            to.push(this.image.data.slice());
            this.image.data.set(from.pop());
            this.update_counts();
            this.changed();
        },
        undo: function() {
            this.restore(this.undo_stack, this.redo_stack);
        },
        redo: function() {
            this.restore(this.redo_stack, this.undo_stack);
        },
        update_counts: function() {
            this.undo_count = this.undo_stack.length;
            this.redo_count = this.redo_stack.length;
        }
    }
};
</script>

<template>
  <div>
      <div class="d-flex flex-wrap align-items-center gap-2 mb-2">
          <div class="btn-group" role="group" aria-label="Tools">
              <button
                  v-for="t in TOOLS"
                  :key="t.id"
                  type="button"
                  class="btn btn-outline-primary"
                  :class="{ active: tool == t.id }"
                  :aria-pressed="tool == t.id"
                  :aria-label="t.name"
                  :title="t.name"
                  v-on:click="tool = t.id">
                  <i :class="['fa', 'fa-' + t.icon]"></i>
              </button>
          </div>
          <div class="btn-group" role="group" aria-label="History">
              <button type="button" class="btn btn-outline-secondary" title="Undo" aria-label="Undo" :disabled="undo_count == 0" v-on:click="undo">
                  <i class="fa fa-rotate-left"></i>
              </button>
              <button type="button" class="btn btn-outline-secondary" title="Redo" aria-label="Redo" :disabled="redo_count == 0" v-on:click="redo">
                  <i class="fa fa-rotate-right"></i>
              </button>
          </div>
          <label class="form-check form-switch mb-0">
              <input type="checkbox" class="form-check-input" v-model="show_grid"/>
              Grid
          </label>
          <label class="form-check form-switch mb-0" title="Only draw on the part where the stroke was started" v-if="regions.length > 0">
              <input type="checkbox" class="form-check-input" v-model="lock_region"/>
              Stay inside part
          </label>
      </div>
      <div class="d-flex flex-wrap align-items-center gap-1 mb-2">
          <input type="color" class="form-control form-control-color me-1" title="Color" aria-label="Color" v-model="color"/>
          <button
              v-for="c in PALETTE"
              :key="c"
              type="button"
              class="swatch"
              :class="{ selected: c == color }"
              :style="{ 'background-color': c }"
              :title="c"
              :aria-label="'Color ' + c"
              v-on:click="color = c">
          </button>
      </div>
      <div
          class="pixels"
          :style="{
              width: `min(100%, ${80 * image.width / image.height}vh)`,
              'background-size': `${200 / image.width}% ${200 / image.height}%`
          }">
          <canvas
              ref="canvas"
              :width="image.width"
              :height="image.height"
              v-on:pointerdown="pointerdown"
              v-on:pointermove="pointermove"
              v-on:pointerup="pointerup"
              v-on:pointercancel="pointerup"
              v-on:lostpointercapture="pointerup"
              v-on:pointerleave="hover = null">
          </canvas>
          <svg :viewBox="`0 0 ${image.width} ${image.height}`" aria-hidden="true">
              <path class="grid" :d="grid_path" v-if="show_grid"/>
              <rect class="region" v-for="r in regions" :key="r.name" :x="r.x" :y="r.y" :width="r.w" :height="r.h"/>
              <rect
                  class="region hover"
                  v-if="hover_region"
                  :x="hover_region.x"
                  :y="hover_region.y"
                  :width="hover_region.w"
                  :height="hover_region.h"
              />
          </svg>
      </div>
      <div class="form-text">{{hover_text}}</div>
  </div>
</template>

<style scoped>
.pixels {
    position: relative;
    /* checkerboard for transparent pixels, one tile covers 2x2 pixels */
    background-image: conic-gradient(#ccc 25%, #eee 0 50%, #ccc 0 75%, #eee 0);
}

.pixels canvas {
    display: block;
    width: 100%;
    image-rendering: pixelated;
    cursor: crosshair;
    /* draw instead of scrolling the page */
    touch-action: none;
}

.pixels svg {
    position: absolute;
    inset: 0;
    width: 100%;
    height: 100%;
    overflow: visible;
    pointer-events: none;
}

.pixels svg * {
    fill: none;
    vector-effect: non-scaling-stroke;
}

.grid {
    stroke: rgba(128, 128, 128, 0.35);
    stroke-width: 1px;
}

.region {
    stroke: rgba(0, 0, 0, 0.6);
    stroke-width: 1px;
}

.region.hover {
    stroke: var(--bs-primary);
    stroke-width: 3px;
}

.swatch {
    width: 1.75rem;
    height: 1.75rem;
    padding: 0;
    border: 1px solid var(--bs-border-color);
    border-radius: var(--bs-border-radius-sm);
}

.swatch.selected {
    outline: 2px solid var(--bs-primary);
    outline-offset: 1px;
}
</style>
