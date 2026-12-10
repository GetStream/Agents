import { keyboardOverlapOf } from "../src/session/list/useKeyboardOverlap";

describe("keyboardOverlapOf", () => {
  // Defect: the list making room for the whole keyboard, though the composer's offset (such as a
  // tab bar) already takes part of it, or for the full height while it is still opening.
  it("is how far the keyboard rises past the offset, as far as it is open", () => {
    expect(keyboardOverlapOf({ height: 300, progress: 1 }, 34)).toBe(266);
    // Halfway through opening, the offset counts by half.
    expect(keyboardOverlapOf({ height: 150, progress: 0.5 }, 34)).toBe(133);
  });

  // Defect: a negative room, which would pull the list down below the composer.
  it("is nothing while the keyboard is down or below the offset", () => {
    expect(keyboardOverlapOf({ height: 0, progress: 0 }, 34)).toBe(0);
    expect(keyboardOverlapOf({ height: 20, progress: 1 }, 34)).toBe(0);
  });
});
