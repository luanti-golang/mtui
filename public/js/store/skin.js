import { reactive } from "vue";

// incremented on every skin change, triggers a reload of the skin previews
export const store = reactive({
    version: 0
});

export const skin_changed = () => store.version++;
