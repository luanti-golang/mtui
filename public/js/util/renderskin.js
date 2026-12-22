
// size of the rendered skin
export const WIDTH = 16;
export const HEIGHT = 32;

// loads an image from a blob
export function load_image(blob) {
    return new Promise((resolve, reject) => {
        const src = URL.createObjectURL(blob);
        const img = new Image();
        img.onerror = function() {
            URL.revokeObjectURL(src);
            reject(new Error("The skin is not a valid image"));
        };
        img.onload = function() {
            URL.revokeObjectURL(src);
            resolve(img);
        };

        // trigger source image load
        img.src = src;
    });
}

// draws the front view of a raw skin (image or canvas)
export function draw_skin(ctx, img) {
    ctx.clearRect(0, 0, WIDTH, HEIGHT);

    // head
    ctx.drawImage(img, 8, 8, 8, 8, 4, 0, 8, 8);
    // chest
    ctx.drawImage(img, 20, 20, 8, 12, 4, 8, 8, 12);
    // leg left
    ctx.drawImage(img, 4, 20, 4, 12, 4, 20, 4, 12);
    // arm left
    ctx.drawImage(img, 44, 20, 4, 12, 0, 8, 4, 12);

    if (img.height === 64) {
        // leg right
        ctx.drawImage(img, 20, 52, 4, 12, 8, 20, 4, 12);
        // arm right
        ctx.drawImage(img, 36, 52, 4, 12, 12, 8, 4, 12);

        // overlays: chest, legs and arms
        ctx.drawImage(img, 20, 36, 8, 12, 4, 8, 8, 12);
        ctx.drawImage(img, 4, 36, 4, 12, 4, 20, 4, 12);
        ctx.drawImage(img, 4, 52, 4, 12, 8, 20, 4, 12);
        ctx.drawImage(img, 44, 36, 4, 12, 0, 8, 4, 12);
        ctx.drawImage(img, 52, 52, 4, 12, 12, 8, 4, 12);
    } else {
        // leg right
        ctx.drawImage(img, 4, 20, 4, 12, 8, 20, 4, 12);
        // arm right
        ctx.drawImage(img, 44, 20, 4, 12, 12, 8, 4, 12);
    }

    // hat
    ctx.drawImage(img, 40, 8, 8, 8, 4, 0, 8, 8);
}

// converts a raw skin image (blob) to a properly rendered data-url
export default async function(blob) {
    const img = await load_image(blob);
    const canvas = document.createElement("canvas");
    canvas.width = WIDTH;
    canvas.height = HEIGHT;
    draw_skin(canvas.getContext("2d"), img);
    return canvas.toDataURL("image/png");
}
