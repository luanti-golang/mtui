<script>
import PixelEditor from "../PixelEditor.vue";
import DefaultLayout from "../layouts/DefaultLayout.vue";
import { get, upload } from "../../api/skin.js";
import { create_skin, decode_skin, encode_skin, to_canvas } from "../../util/skin_image.js";
import { get_regions } from "../../util/skin_regions.js";
import { same_data } from "../../util/pixels.js";
import { draw_skin, WIDTH, HEIGHT } from "../../util/renderskin.js";
import { START } from "../../util/breadcrumbs.js";
import { confirm } from "../../store/confirm.js";
import { success, error } from "../../store/toast.js";
import { skin_changed } from "../../store/skin.js";

async function confirm_leave() {
    if (!this.dirty) {
        return true;
    }
    return await confirm({
        title: "Discard unsaved changes?",
        message: "The changes to this skin will be lost.",
        confirm_label: "Discard changes"
    });
}

export default {
    components: {
        "pixel-editor": PixelEditor,
        "default-layout": DefaultLayout
    },
    data: function() {
        return {
            WIDTH,
            HEIGHT,
            // ImageData, modified in-place by the editor
            image: null,
            load_error: null,
            // false if the slot is empty
            exists: false,
            dirty: false,
            saving: false
        };
    },
    created: function() {
        this.load();
    },
    mounted: function() {
        window.addEventListener("beforeunload", this.warn_unsaved);
    },
    unmounted: function() {
        window.removeEventListener("beforeunload", this.warn_unsaved);
    },
    beforeRouteLeave: confirm_leave,
    // other slot
    beforeRouteUpdate: confirm_leave,
    computed: {
        skin_id: function() {
            return this.$route.params.id;
        },
        regions: function() {
            return get_regions(this.image.height);
        },
        breadcrumb: function() {
            return [START, {
                icon: "user-astronaut",
                name: "Skin",
                link: "/skin"
            }, {
                icon: "pencil",
                name: `Edit skin #${this.skin_id}`,
                link: `/skin/${this.skin_id}/edit`
            }];
        }
    },
    methods: {
        load: async function() {
            const skin_id = this.skin_id;
            this.image = null;
            this.load_error = null;
            this.dirty = false;
            try {
                const blob = await get(skin_id);
                const image = blob ? await decode_skin(blob) : create_skin();
                if (skin_id != this.skin_id) {
                    // superseded by another slot
                    return;
                }
                this.exists = blob != null;
                this.image = image;
                // not reactive: pixels of the last saved state
                this.saved_data = image.data.slice();
                await this.$nextTick();
                this.draw_preview();
            } catch (e) {
                if (skin_id == this.skin_id) {
                    this.load_error = e.message;
                }
            }
        },
        draw_preview: function() {
            if (this.$refs.preview) {
                draw_skin(this.$refs.preview.getContext("2d"), to_canvas(this.image));
            }
        },
        changed: function() {
            this.dirty = !same_data(this.saved_data, this.image.data);
            this.draw_preview();
        },
        warn_unsaved: function(e) {
            if (this.dirty) {
                e.preventDefault();
                e.returnValue = "";
            }
        },
        save: async function() {
            const skin_id = this.skin_id;
            const image = this.image;
            // the image can be modified while the upload is running
            const data = image.data.slice();
            this.saving = true;
            try {
                let blob;
                try {
                    blob = await encode_skin(image);
                } catch (e) {
                    error("Save failed", e.message);
                    return;
                }
                await upload(skin_id, blob);
                success(`Skin #${skin_id} saved`);
                skin_changed();
                if (image == this.image) {
                    this.exists = true;
                    this.saved_data = data;
                    this.dirty = !same_data(data, image.data);
                }
            } catch {
                // already shown as a toast by the api call
            } finally {
                this.saving = false;
            }
        }
    },
    watch: {
        skin_id: function(id) {
            // undefined while leaving the page
            if (id) {
                this.load();
            }
        }
    }
};
</script>

<template>
  <default-layout icon="user-astronaut" title="Skin" :breadcrumb="breadcrumb">
      <h3>
          Skin #{{skin_id}}
          <small class="text-muted">editor</small>
      </h3>
      <div class="alert alert-danger" v-if="load_error">
          {{load_error}}
      </div>
      <i class="fa-solid fa-spinner fa-spin" v-else-if="!image"></i>
      <div class="row" v-else>
          <div class="col-lg-9 mb-3">
              <pixel-editor :key="skin_id" :image="image" :regions="regions" v-on:change="changed"/>
          </div>
          <div class="col-lg-3">
              <div class="card">
                  <div class="card-header">Preview</div>
                  <div class="card-body">
                      <canvas
                          ref="preview"
                          :width="WIDTH"
                          :height="HEIGHT"
                          role="img"
                          aria-label="Skin preview"
                          style="image-rendering: pixelated; height: 256px; width: 128px;">
                      </canvas>
                      <hr>
                      <button type="button" class="btn btn-success" :disabled="saving || (exists && !dirty)" v-on:click="save">
                          <i class="fa-solid" :class="saving ? 'fa-spinner fa-spin' : 'fa-floppy-disk'"></i>
                          Save
                      </button>
                      <span class="ms-2 text-muted" v-if="dirty">Unsaved changes</span>
                  </div>
              </div>
              <div class="alert alert-info mt-3" v-if="image.height == 32">
                  <i class="fa fa-info-circle"></i>
                  This skin uses the 64x32 format: both arms and both legs share the same pixels.
              </div>
              <div class="alert alert-info mt-3" v-if="!exists">
                  <i class="fa fa-info-circle"></i>
                  <b>Note:</b> New skins in empty slots need a server-restart to become available ingame
              </div>
          </div>
      </div>
  </default-layout>
</template>
