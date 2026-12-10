import assert from 'node:assert/strict';
import { describe, it } from 'node:test';
import type { ChapterNarration } from './api.ts';
import { chapterState, chapterTitle, hasUnnarrated, nextChapter } from './chapters.ts';

const n = (chunks: number, narrated: number): ChapterNarration => ({
  idx: 0,
  chunks,
  narrated,
  duration_ms: 0,
});

describe('chapterTitle', () => {
  it('uses the title, and numbers a chapter that has none', () => {
    assert.equal(chapterTitle({ idx: 2, title: ' Loomings ' }), 'Loomings');
    assert.equal(chapterTitle({ idx: 2, title: '  ' }), 'Chapter 3');
  });
});

describe('chapterState', () => {
  it('says reading for the chapter on screen whatever else is true of it', () => {
    assert.equal(chapterState(1, 1, n(4, 4)), 'reading');
  });

  it('tells recorded, partly recorded and not recorded apart', () => {
    assert.equal(chapterState(0, 1, n(4, 4)), 'narrated');
    assert.equal(chapterState(0, 1, n(4, 2)), 'part');
    assert.equal(chapterState(0, 1, n(4, 0)), 'none');
  });

  it('is not narrated while the list is unknown or the chapter is empty', () => {
    assert.equal(chapterState(0, 1, undefined), 'none');
    assert.equal(chapterState(0, 1, n(0, 0)), 'none');
  });
});

describe('the rest of the book', () => {
  it('finds whether anything is left to record, ignoring empty chapters', () => {
    assert.equal(hasUnnarrated([n(4, 4), n(0, 0)]), false);
    assert.equal(hasUnnarrated([n(4, 4), n(3, 1)]), true);
    assert.equal(hasUnnarrated([]), false);
  });

  it('knows the end of the book', () => {
    assert.equal(nextChapter(3, 0), 1);
    assert.equal(nextChapter(3, 2), null);
  });
});
