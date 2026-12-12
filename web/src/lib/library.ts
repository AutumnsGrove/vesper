// What the library screen decides, kept out of the components so Node can test it. The service reports
// counts (docs/API.md); the words "finished", "narrated" and "reading" are defined here, once.

import type { DocumentSummary } from './api.ts';

export type Filter = 'all' | 'reading' | 'narrated' | 'pasted';

export const FILTERS: readonly { id: Filter; label: string }[] = [
  { id: 'all', label: 'All' },
  { id: 'reading', label: 'Reading' },
  { id: 'narrated', label: 'Narrated' },
  { id: 'pasted', label: 'Pasted' },
];

/** Every chunk has its recording. A document with no chunks has nothing to record, so it is not. */
export function isNarrated(d: DocumentSummary): boolean {
  return d.chunks > 0 && d.narrated >= d.chunks;
}

/** The saved position is in the last chunk. Not a claim about the last word: close enough for a shelf. */
export function isFinished(d: DocumentSummary): boolean {
  return d.progress !== null && d.chunks > 0 && d.progress.chunk >= d.chunks - 1;
}

/** Started and not finished. */
export function isReading(d: DocumentSummary): boolean {
  return d.progress !== null && !isFinished(d);
}

/** How far through the document the reader is, 0 to 1. */
export function readFraction(d: DocumentSummary): number {
  if (!d.progress || d.chunks === 0) return 0;
  if (isFinished(d)) return 1;
  return Math.min(1, d.progress.chunk / d.chunks);
}

export function matches(d: DocumentSummary, filter: Filter): boolean {
  switch (filter) {
    case 'all':
      return true;
    case 'reading':
      return isReading(d);
    case 'narrated':
      return isNarrated(d);
    case 'pasted':
      return d.source === 'paste';
  }
}

/** Filter, then search by title. The service already lists newest first, and that order is kept. */
export function visible(docs: DocumentSummary[], filter: Filter, query: string): DocumentSummary[] {
  const needle = query.trim().toLowerCase();
  return docs.filter(
    (d) => matches(d, filter) && (needle === '' || d.title.toLowerCase().includes(needle)),
  );
}

/** The document to offer as "Continue": the one read most recently that is not finished. */
export function continueWith(docs: DocumentSummary[]): DocumentSummary | null {
  let best: DocumentSummary | null = null;
  for (const d of docs) {
    if (!isReading(d)) continue;
    // Stamps are fixed-width UTC (2006-01-02T15:04:05.000Z), so string order is time order.
    if (!best || d.progress!.updated_at > best.progress!.updated_at) best = d;
  }
  return best;
}

/** "9 min", "3 h 05 m". Under a minute is "1 min": the shelf never says "0". */
export function formatDuration(ms: number): string {
  const minutes = Math.max(1, Math.round(ms / 60_000));
  if (minutes < 60) return `${minutes} min`;
  const h = Math.floor(minutes / 60);
  return `${h} h ${String(minutes % 60).padStart(2, '0')} m`;
}

export function narrationStatus(d: DocumentSummary): string {
  if (isFinished(d)) return 'Finished';
  if (isNarrated(d)) return 'Narrated';
  if (d.narrated > 0 && d.chunks > 0) {
    // Never "100%" for a document that is short of it.
    return `Part narrated, ${Math.min(99, Math.floor((d.narrated / d.chunks) * 100))}%`;
  }
  return 'Not narrated';
}

/** The line under a title: kind, length, status. Length is audio when there is some, words when not. */
export function metaLine(d: DocumentSummary): string {
  const kind = KIND[d.source] ?? 'Text';
  const length =
    d.duration_ms !== null && isNarrated(d)
      ? formatDuration(d.duration_ms)
      : `${d.word_count.toLocaleString('en-US')} words`;
  return `${kind} · ${length} · ${narrationStatus(d)}`;
}

/** How a source kind is worded on the shelf. A book is not a saved link, and a link is not a book. */
const KIND: Record<string, string> = {
  paste: 'Text',
  txt: 'Text',
  md: 'Text',
  epub: 'Book',
  url: 'Saved link',
};

/** One letter for the cover tile: the first letter or digit of the title. */
export function coverLetter(title: string): string {
  const m = /[\p{L}\p{N}]/u.exec(title);
  return m ? m[0].toUpperCase() : '·';
}

/** A hue from the id, so a document keeps its color on every device. FNV-1a, which is enough to spread. */
export function coverHue(id: string): number {
  let h = 0x811c9dc5;
  for (let i = 0; i < id.length; i++) {
    h ^= id.charCodeAt(i);
    h = Math.imul(h, 0x01000193);
  }
  return (h >>> 0) % 360;
}

/**
 * Every page of a paged endpoint, in order. The service lists fifty at a time behind an opaque cursor, so the
 * whole shelf — which search, the filter pills and Continue all rank against — means following the cursor to
 * the end. A cursor the server hands back twice would loop forever, so a repeated one is treated as the end.
 */
export async function everyPage<T>(
  fetchPage: (cursor: string | null) => Promise<{ items: T[]; next: string | null }>,
): Promise<T[]> {
  const out: T[] = [];
  const followed = new Set<string>();
  let cursor: string | null = null;
  for (;;) {
    const page = await fetchPage(cursor);
    out.push(...page.items);
    if (page.next === null || followed.has(page.next)) return out;
    followed.add(page.next);
    cursor = page.next;
  }
}
