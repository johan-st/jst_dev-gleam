// Reject very large pixel buffers before asking the browser to decode them.
// The browser still verifies that the complete image decodes.
function dimensions(data, type) {
  if (type === "image/png") {
    if (data.getUint32(0) !== 0x89504e47 || data.getUint32(4) !== 0x0d0a1a0a ||
        data.getUint32(8) !== 13 || data.getUint32(12) !== 0x49484452) return;
    return [data.getUint32(16), data.getUint32(20)];
  }
  if (data.getUint16(0) !== 0xffd8) return;
  // JPEG frame headers follow optional metadata and quantization tables.
  let i = 2;
  while (i < data.byteLength) {
    if (data.getUint8(i++) !== 0xff) return;
    while (data.getUint8(i) === 0xff) i++;
    const marker = data.getUint8(i++);
    const size = data.getUint16(i);
    if (marker === 0xda || marker === 0xd9 || size < 2 || i + size > data.byteLength) return;
    if (marker >= 0xc0 && marker <= 0xcf && ![0xc4, 0xc8, 0xcc].includes(marker)) {
      if (size < 8) return;
      return [data.getUint16(i + 5), data.getUint16(i + 3)];
    }
    i += size;
  }
}

async function resize(image, type, maxBytes, maxSide) {
  const canvas = document.createElement("canvas");
  const ctx = canvas.getContext("2d");
  const longest = Math.max(image.width, image.height);
  const qualities = type === "image/jpeg" ? [0.85, 0.70] : [undefined];
  try {
    // Keep PNG transparency and retry from the original pixels on each pass.
    for (let side = Math.min(2048, longest, maxSide); side > 0; side = Math.floor(side * 0.8)) {
      canvas.width = Math.max(1, Math.round(image.width * side / longest));
      canvas.height = Math.max(1, Math.round(image.height * side / longest));
      ctx.imageSmoothingQuality = "high";
      ctx.drawImage(image, 0, 0, canvas.width, canvas.height);
      for (const quality of qualities) {
        const blob = await new Promise(resolve => canvas.toBlob(resolve, type, quality));
        if (!blob?.size || blob.type !== type) return;
        if (blob.size <= maxBytes) return blob;
      }
    }
  } finally {
    canvas.width = canvas.height = 0;
  }
}

// Use a data URL only for the final bounded file. It expires with the model.
function preview(file, type) {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(reader.result);
    reader.onerror = reader.onabort = reject;
    reader.readAsDataURL(file.slice(0, file.size, type));
  });
}

/** Prepare a JPEG or PNG locally. The returned file is also the preview source. */
export async function prepareImage(file, maxBytes, maxSide, done) {
  const fail = error => done(file, file.size, "", false, error);
  const invalid = "Could not open this image. Choose a JPEG or PNG.";
  const type = /\.png$/i.test(file.name) ? "image/png" : "image/jpeg";
  let prepared = file;
  let url;
  try {
    if (file.size > 20 * 1024 * 1024) return fail("Choose an image up to 20 MiB.");
    const [width, height] = dimensions(new DataView(await file.arrayBuffer()), type) ?? [];
    if (!width || !height) return fail(invalid);
    if (width * height > 24_000_000) return fail("Choose an image up to 24 megapixels.");
    const image = await createImageBitmap(file, {imageOrientation:"from-image"});
    try {
      if (file.size > maxBytes || width > maxSide || height > maxSide) {
        const blob = await resize(image, type, maxBytes, maxSide);
        if (!blob) return fail("Could not resize this image. Choose a smaller copy.");
        prepared = new File([blob], file.name, {type});
      }
    } finally {
      image.close();
    }
    url = await preview(prepared, type);
  } catch {
    return fail(invalid);
  }
  done(prepared, prepared.size, url, prepared !== file, "");
}
