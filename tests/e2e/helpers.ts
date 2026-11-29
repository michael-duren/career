import type { Locator } from '@playwright/test';

/** Returns value, or fails the test when it is null or undefined. */
export function defined<T>(value: T | null | undefined, what = 'value'): T {
  if (value === null || value === undefined) throw new Error(`Expected ${what} to be present.`);
  return value;
}

/** Returns list[index], or fails the test when the list is shorter. */
export function nth<T>(list: readonly T[], index: number): T {
  return defined(list[index], `item ${String(index)}`);
}

/** Returns the environment variable, or fallback when it is unset or empty. */
export function envOr(name: string, fallback: string): string {
  const value = process.env[name];
  return value !== undefined && value !== '' ? value : fallback;
}

/** Returns the locator's bounding box, or fails the test when it is not rendered. */
export async function boxOf(locator: Locator) {
  return defined(await locator.boundingBox(), 'a bounding box');
}
