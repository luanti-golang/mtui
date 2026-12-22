<script>

import { get, upload, remove } from "../api/skin.js";
import renderskin from "../util/renderskin.js";
import { confirm } from "../store/confirm.js";
import { success } from "../store/toast.js";
import { skin_changed } from "../store/skin.js";

export default {
    props: ["skin_id"],
    data: function() {
        return {
            busy: false,
            // slot contains a file, even if it can't be displayed
            occupied: false,
            current_image: null,
            load_error: null
        };
    },
    mounted: function() {
        this.run(this.update);
    },
    methods: {
        run: async function(fn) {
            this.busy = true;
            try {
                await fn();
            } catch {
                // already shown as a toast by the api call
            } finally {
                this.busy = false;
            }
        },
        update: async function() {
            this.load_error = null;
            try {
                const b = await get(this.skin_id);
                this.occupied = b != null;
                this.current_image = b ? await renderskin(b) : null;
            } catch (e) {
                this.current_image = null;
                this.load_error = e.message;
            }
        },
        upload: async function(e) {
            const file = e.target.files[0];
            if (!file) {
                // file dialog canceled
                return;
            }
            await this.run(async () => {
                await upload(this.skin_id, file);
                success(`Skin #${this.skin_id} uploaded`);
                skin_changed();
                await this.update();
            });
            // allow selecting the same file again
            e.target.value = "";
        },
        remove: async function(){
            const ok = await confirm({
                title: `Remove skin #${this.skin_id}?`,
                message: "The uploaded skin image will be deleted.",
                confirm_label: "Remove"
            });
            if (!ok) {
                return;
            }
            await this.run(async () => {
                await remove(this.skin_id);
                success(`Skin #${this.skin_id} removed`);
                skin_changed();
                await this.update();
            });
        }
    }
};
</script>

<template>
  <div class="card">
      <div class="card-header">
          Skin #{{skin_id}}
          <i class="fa-solid fa-spinner fa-spin" v-if="busy"></i>
      </div>
      <div class="card-body">
          <img
              style="image-rendering: pixelated; height: 128px; width: 64px;"
              :src="current_image"
              :alt="'Skin #' + skin_id"
              v-if="current_image"
          />
          <div class="alert alert-danger" v-else-if="load_error">
              {{load_error}}
          </div>
          <div class="alert alert-primary" v-else>
              Empty
          </div>
          <hr>
          <input
              type="file"
              class="form-control"
              accept="image/png"
              :aria-label="'Upload skin #' + skin_id"
              :disabled="busy"
              v-on:change="upload"
          />
          <div class="form-text">PNG, 64x32 or 64x64, max. 20 kB</div>
          <router-link class="btn btn-primary mt-2 me-2" :to="`/skin/${skin_id}/edit`" v-if="!busy && !load_error">
              <i class="fa" :class="occupied ? 'fa-pencil' : 'fa-plus'"></i>
              {{occupied ? "Edit" : "Create"}}
          </router-link>
          <button type="button" class="btn btn-warning mt-2" :disabled="busy" v-on:click="remove" v-if="occupied">
              <i class="fa fa-trash"></i>
              Remove
          </button>
      </div>
  </div>
</template>
