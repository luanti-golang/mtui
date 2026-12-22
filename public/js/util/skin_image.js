import { load_image } from "./renderskin.js";
import { draw_default_skin } from "./skin_regions.js";

function create_canvas(width, height) {
    const canvas = document.createElement("canvas");
    canvas.width = width;
    canvas.height = height;
    return canvas;
}

// new 64x64 skin with a simple character
export function create_skin() {
    const image = new ImageData(64, 64);
    draw_default_skin(image);
    return image;
}

// converts a skin png (blob) to an ImageData object
export async function decode_skin(blob) {
    const img = await load_image(blob);
    if (img.width != 64 || (img.height != 32 && img.height != 64)) {
        throw new Error(`Unsupported skin size: ${img.width}x${img.height}, expected 64x32 or 64x64`);
    }
    const ctx = create_canvas(img.width, img.height).getContext("2d");
    ctx.drawImage(img, 0, 0);
    return ctx.getImageData(0, 0, img.width, img.height);
}

export function to_canvas(image) {
    const canvas = create_canvas(image.width, image.height);
    canvas.getContext("2d").putImageData(image, 0, 0);
    return canvas;
}

// converts an ImageData object to a png (blob)
export function encode_skin(image) {
    return new Promise((resolve, reject) => {
        to_canvas(image).toBlob(
            blob => blob ? resolve(blob) : reject(new Error("The skin could not be converted to a png")),
            "image/png"
        );
    });
}
