import assert from 'node:assert/strict';
import { describe, it } from 'node:test';
import { currentChunk, isDimmed } from './focus.ts';
import type { Word } from './timeline.ts';

// Two narratable sentences, then a line that was never narrated (chunk -1, as layout.ts gives it).
const words: Word[] = [
  [0, 4, 0, 300, 0, 0],
  [5, 8, 300, 500, 0, 1],
  [10, 12, 900, 1100, 1, 0],
  [13, 15, 1100, 1400, 1, 1],
];

describe('currentChunk', () => {
  it('is -1 before the first word and with no words at all', () => {
    assert.equal(currentChunk(words, -1), -1);
    assert.equal(currentChunk([], 0), -1);
  });

  it('is the sentence of the current word', () => {
    assert.equal(currentChunk(words, 0), 0);
    assert.equal(currentChunk(words, 1), 0);
    assert.equal(currentChunk(words, 2), 1);
    assert.equal(currentChunk(words, 3), 1);
  });

  it('is -1 for an index past the timeline rather than throwing', () => {
    assert.equal(currentChunk(words, 99), -1);
  });
});

describe('isDimmed', () => {
  it('dims nothing before the first word, because nothing is current yet', () => {
    assert.equal(isDimmed(0, -1), false);
    assert.equal(isDimmed(1, -1), false);
    assert.equal(isDimmed(-1, -1), false);
  });

  it('dims every sentence but the current one', () => {
    assert.equal(isDimmed(0, 0), false);
    assert.equal(isDimmed(1, 0), true);
    assert.equal(isDimmed(0, 1), true);
    assert.equal(isDimmed(1, 1), false);
  });

  it('dims text that was never narrated once a sentence is current', () => {
    assert.equal(isDimmed(-1, 0), true);
  });

  it('keeps the last sentence lit after the last word, where the highlight stays', () => {
    // wordAtTime holds the final word, so the playhead is still in the last sentence when the audio ends.
    assert.equal(isDimmed(1, currentChunk(words, 3)), false);
    assert.equal(isDimmed(0, currentChunk(words, 3)), true);
  });
});
