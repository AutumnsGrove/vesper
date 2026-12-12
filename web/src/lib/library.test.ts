import assert from 'node:assert/strict';
import { describe, it } from 'node:test';
import type { DocumentSummary } from './api.ts';
import {
  continueWith,
  coverHue,
  everyPage,
  coverLetter,
  formatDuration,
  isFinished,
  isReading,
  metaLine,
  readFraction,
  visible,
} from './library.ts';

function doc(over: Partial<DocumentSummary> = {}): DocumentSummary {
  return {
    id: 'a',
    title: 'Notes',
    source: 'paste',
    word_count: 1200,
    chapters: 1,
    chunks: 10,
    narrated: 0,
    duration_ms: null,
    progress: null,
    created_at: '2026-12-01T00:00:00.000Z',
    ...over,
  };
}
const at = (chunk: number, updated_at = '2026-12-02T00:00:00.000Z') => ({
  chunk,
  chapter: 0,
  word: 0,
  updated_at,
});

describe('reading state', () => {
  it('is reading from the first save until the last chunk', () => {
    assert.equal(isReading(doc()), false);
    assert.equal(isReading(doc({ progress: at(0) })), true);
    assert.equal(isReading(doc({ progress: at(8) })), true);
    assert.equal(isFinished(doc({ progress: at(9) })), true);
    assert.equal(isReading(doc({ progress: at(9) })), false);
  });

  it('measures how far along, and never finishes a document with no chunks', () => {
    assert.equal(readFraction(doc({ progress: at(5) })), 0.5);
    assert.equal(readFraction(doc({ progress: at(9) })), 1);
    assert.equal(readFraction(doc()), 0);
    assert.equal(isFinished(doc({ chunks: 0, progress: at(0) })), false);
  });
});

describe('visible', () => {
  const docs = [
    doc({ id: '1', title: 'Moby-Dick', source: 'link', progress: at(2) }),
    doc({ id: '2', title: 'Meditations', narrated: 10, duration_ms: 540_000 }),
    doc({ id: '3', title: 'Notes on a quiet week', narrated: 4 }),
  ];
  const ids = (list: DocumentSummary[]) => list.map((d) => d.id).join();

  it('applies each filter and keeps the order it was given', () => {
    assert.equal(ids(visible(docs, 'all', '')), '1,2,3');
    assert.equal(ids(visible(docs, 'reading', '')), '1');
    assert.equal(ids(visible(docs, 'narrated', '')), '2');
    assert.equal(ids(visible(docs, 'pasted', '')), '2,3');
  });

  it('searches titles without caring about case or edge spaces', () => {
    assert.equal(ids(visible(docs, 'all', '  MED ')), '2');
    assert.equal(ids(visible(docs, 'pasted', 'quiet')), '3');
    assert.equal(ids(visible(docs, 'reading', 'quiet')), '');
  });
});

describe('continueWith', () => {
  it('picks the unfinished document read most recently', () => {
    const docs = [
      doc({ id: 'old', progress: at(2, '2026-12-01T09:00:00.000Z') }),
      doc({ id: 'new', progress: at(3, '2026-12-03T09:00:00.000Z') }),
      doc({ id: 'done', progress: at(9, '2026-12-09T09:00:00.000Z') }),
      doc({ id: 'unread' }),
    ];
    assert.equal(continueWith(docs)?.id, 'new');
  });

  it('is null when nothing is in progress', () => {
    assert.equal(continueWith([doc(), doc({ progress: at(9) })]), null);
    assert.equal(continueWith([]), null);
  });
});

describe('words on the shelf', () => {
  it('formats durations', () => {
    assert.equal(formatDuration(5_000), '1 min');
    assert.equal(formatDuration(9 * 60_000), '9 min');
    assert.equal(formatDuration(3 * 3_600_000 + 5 * 60_000), '3 h 05 m');
  });

  it('says what a document is and how far narration got', () => {
    assert.equal(metaLine(doc()), 'Text · 1,200 words · Not narrated');
    assert.equal(metaLine(doc({ source: 'epub' })), 'Book · 1,200 words · Not narrated');
    assert.equal(metaLine(doc({ source: 'url' })), 'Saved link · 1,200 words · Not narrated');
    assert.equal(
      metaLine(doc({ narrated: 6, duration_ms: 120_000 })),
      'Text · 1,200 words · Part narrated, 60%',
    );
    assert.equal(metaLine(doc({ narrated: 10, duration_ms: 540_000 })), 'Text · 9 min · Narrated');
    assert.equal(
      metaLine(doc({ narrated: 10, duration_ms: 540_000, progress: at(9) })),
      'Text · 9 min · Finished',
    );
    assert.match(metaLine(doc({ chunks: 1000, narrated: 999 })), /99%/);
  });

  it('gives each cover a letter and a stable hue', () => {
    assert.equal(coverLetter('  “the time machine”'), 'T');
    assert.equal(coverLetter('Éclair'), 'É');
    assert.equal(coverLetter('***'), '·');
    assert.equal(coverHue('abc'), coverHue('abc'));
    assert.ok(coverHue('abc') >= 0 && coverHue('abc') < 360);
  });
});

describe('everyPage', () => {
  it('follows the cursor to the end, so the shelf is the whole library', async () => {
    const pages = [
      { items: ['a', 'b'], next: 'c1' },
      { items: ['c', 'd'], next: 'c2' },
      { items: ['e'], next: null },
    ];
    const asked: (string | null)[] = [];
    const got = await everyPage(async (cursor) => {
      asked.push(cursor);
      return pages[asked.length - 1]!;
    });
    assert.deepEqual(got, ['a', 'b', 'c', 'd', 'e']);
    assert.deepEqual(asked, [null, 'c1', 'c2']);
  });

  it('stops when the server hands back a cursor it already gave', async () => {
    let calls = 0;
    const got = await everyPage(async () => {
      calls++;
      return { items: [calls], next: 'same' };
    });
    assert.deepEqual(got, [1, 2]);
    assert.equal(calls, 2);
  });
});
