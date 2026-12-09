import type { StateStore } from "@stream-io/state-store";

/**
 * @internal Publishes `next` to `store`, frozen, unless every field of it is the one the store
 * holds already: a state is the same object until something in it changed.
 */
export function publishChanged<T extends Record<string, unknown>>(store: StateStore<T>, next: T): void {
  const current = store.getLatestValue();
  const keys = Object.keys(next);
  if (keys.length === Object.keys(current).length && keys.every((key) => Object.is(current[key], next[key]))) {
    return;
  }
  store.next(Object.freeze(next));
}

/** @internal Whether `a` and `b` hold the same items, in the same order. */
export function sameItems<T>(a: readonly T[], b: readonly T[]): boolean {
  return a === b || (a.length === b.length && a.every((item, index) => item === b[index]));
}
