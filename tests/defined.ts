import assert from 'node:assert/strict';

/** Returns value after asserting it is present, so a missing lookup fails as an assertion rather than a TypeError. */
export function defined<T>(value: T | null | undefined, message = 'expected a value'): T {
  assert.ok(value !== undefined && value !== null, message);
  return value;
}
