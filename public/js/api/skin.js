import { protected_fetch } from "./util.js";

export const upload = (id, data) => protected_fetch(`api/skin/${id}`, {
    method: "POST",
    body: data
});

// resolves to null if the slot is empty
export const get = id => fetch(`api/skin/${id}`).then(async r => {
    if (r.status == 404) {
        return null;
    }
    if (!r.ok) {
        throw new Error(await r.text() || r.statusText);
    }
    return r.blob();
});

export const remove = id => protected_fetch(`api/skin/${id}`, {
    method: "DELETE"
});
