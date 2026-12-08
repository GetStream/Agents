import { describe, expect, it } from "vitest";

import { fitWithin, LONGEST_PHOTO_SIDE } from "../src/composer/photos.js";

describe("fitWithin", () => {
  it("shrinks a photo so its longest side fits, keeping its shape", () => {
    expect(fitWithin(4032, 3024, LONGEST_PHOTO_SIDE)).toEqual({ width: 1280, height: 960 });
    expect(fitWithin(3024, 4032, LONGEST_PHOTO_SIDE)).toEqual({ width: 960, height: 1280 });
  });

  it("never enlarges a small one", () => {
    expect(fitWithin(640, 480, LONGEST_PHOTO_SIDE)).toEqual({ width: 640, height: 480 });
  });
});
