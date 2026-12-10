import assert from 'node:assert/strict';
import { describe, it } from 'node:test';
import { DEFAULT_LOOK, PILL_IDS, TYPEFACES, lookVars, pillColor, type Look } from './appearance.ts';

describe('lookVars', () => {
  it('sets all six properties the page reads', () => {
    assert.deepEqual(Object.keys(lookVars(DEFAULT_LOOK)).sort(), [
      '--band',
      '--line-height',
      '--pill',
      '--pill-ink',
      '--read-face',
      '--text-size',
    ]);
  });

  it('turns size and spacing into the units the CSS expects', () => {
    const v = lookVars({ ...DEFAULT_LOOK, text_size: 24, line_height: 1.9 });
    assert.equal(v['--text-size'], '24px');
    assert.equal(v['--line-height'], '1.9');
  });

  it('gives every pill its own color and its own band', () => {
    const colors = new Set(PILL_IDS.map((p) => pillColor(p)));
    assert.equal(colors.size, PILL_IDS.length);
    const bands = new Set(PILL_IDS.map((pill) => lookVars({ ...DEFAULT_LOOK, pill })['--band']));
    assert.equal(bands.size, PILL_IDS.length);
  });

  it('knows every typeface the server allows, and falls back rather than failing on one it does not', () => {
    assert.deepEqual(
      TYPEFACES.map((t) => t.id),
      ['atkinson', 'lexend', 'serif'],
    );
    const odd = { ...DEFAULT_LOOK, typeface: 'comic' } as unknown as Look;
    assert.equal(lookVars(odd)['--read-face'], TYPEFACES[0]!.stack);
  });
});
