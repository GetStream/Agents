/**
 * The parts of the SDK that need a filesystem.
 *
 * Kept out of the main entry so a browser bundle never has to resolve `node:fs`.
 */

export { loadFolder } from "./folder.js";
