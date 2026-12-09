import type { ImageSource } from "@stream-io/stream-agents";

/**
 * Pictures from the composer, as the router takes them.
 *
 * The composer holds files; a question takes an image by URL, and a page has nowhere public to
 * put one. So each is shrunk and sent inline, as a data URI: a photo straight off a phone's
 * camera is several megabytes, which is more than a model needs to read it.
 */

/** The longest side a picture is sent at, in pixels. */
export const LONGEST_PHOTO_SIDE = 1280;

/** The size an image of `width` by `height` is drawn at, so that its longest side fits `longest`. */
export const fitWithin = (width: number, height: number, longest: number): { width: number; height: number } => {
  const scale = Math.min(1, longest / Math.max(width, height));
  return { width: Math.round(width * scale), height: Math.round(height * scale) };
};

const source = async (file: File): Promise<ImageSource | undefined> => {
  if (!file.type.startsWith("image/")) {
    return undefined;
  }
  // Turned the way the camera held it, as the phones do.
  const bitmap = await createImageBitmap(file, { imageOrientation: "from-image" });
  const size = fitWithin(bitmap.width, bitmap.height, LONGEST_PHOTO_SIDE);
  const canvas = document.createElement("canvas");
  canvas.width = size.width;
  canvas.height = size.height;
  canvas.getContext("2d")?.drawImage(bitmap, 0, 0, size.width, size.height);
  bitmap.close();
  return { url: canvas.toDataURL("image/jpeg", 0.7) };
};

/** Each file that reads as a picture, ready to ask with. One that does not is left out. */
export const photoSources = async (files: readonly File[]): Promise<ImageSource[]> => {
  const sources = await Promise.all(files.map((file) => source(file).catch(() => undefined)));
  return sources.filter((each): each is ImageSource => each !== undefined);
};
