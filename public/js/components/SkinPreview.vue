<script>
import { get_skin } from "../api/playerinfo.js";
import renderskin from "../util/renderskin.js";
import { store } from "../store/skin.js";

export default {
    props: ["playername"],
    data: function() {
        return {
            image_src: null
        };
    },
    mounted: function() {
        this.update();
    },
    computed: {
        source: function() {
            return `${this.playername}/${store.version}`;
        }
    },
    methods: {
        update: async function() {
            const source = this.source;
            let image_src = null;
            try {
                image_src = await renderskin(await get_skin(this.playername));
            } catch {
                // not available, show the fallback icon
            }
            if (source == this.source) {
                // not superseded by a newer update
                this.image_src = image_src;
            }
        }
    },
    watch: {
        source: "update"
    }
};
</script>

<template>
  <img :src="image_src" v-if="image_src" height="32" width="16"/>
  <i class="fas fa-user" v-else></i>
</template>
