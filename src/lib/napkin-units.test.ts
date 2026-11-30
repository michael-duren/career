import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { z } from 'zod';
import { parseAnswer } from './napkin-units';

// The fixture the Go parser runs too (internal/napkin/units_test.go), so the two parsers cannot drift.
const fixture = z
  .array(
    z
      .object({
        input: z.string(),
        unit: z.enum(['count', 'rate', 'bytes', 'bitrate', 'ms', 'int']),
        value: z.number().optional(),
        note: z.string().optional(),
        error: z.string().optional(),
      })
      .strict(),
  )
  .min(1)
  .parse(JSON.parse(readFileSync(new URL('../../internal/napkin/testdata/parse_cases.json', import.meta.url), 'utf8')));

const closeTo = (a: number, b: number) => a === b || Math.abs(a - b) <= 1e-9 * Math.max(Math.abs(a), Math.abs(b));

describe('parseAnswer against internal/napkin/testdata/parse_cases.json', () => {
  for (const c of fixture) {
    it(`${c.unit} ${JSON.stringify(c.input)}`, () => {
      expect((c.value === undefined) !== (c.error === undefined), 'exactly one of value or error').toBe(true);
      const got = parseAnswer(c.input, c.unit);
      if (c.error !== undefined) {
        expect(got).toEqual({ ok: false, error: c.error });
        return;
      }
      if (!got.ok) throw new Error(`rejected with ${got.error}`);
      expect(closeTo(got.value, c.value ?? Number.NaN), `${String(got.value)} vs ${String(c.value)}`).toBe(true);
      expect(got.note).toBe(c.note ?? '');
    });
  }
});

describe('parseAnswer', () => {
  it('does not read inherited object keys as units', () => {
    expect(parseAnswer('5 constructor', 'count')).toEqual({ ok: false, error: 'Unknown unit "constructor"' });
    expect(parseAnswer('5 tostring', 'bytes')).toEqual({ ok: false, error: 'Unknown unit "tostring"' });
  });
});
