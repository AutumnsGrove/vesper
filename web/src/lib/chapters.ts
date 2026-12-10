// How the contents list words a chapter. Pure, so Node tests it.

import type { Chapter, ChapterNarration } from './api.ts';

/** A chapter's own title, or "Chapter 3" when the source gave it none (a pasted text's one chapter is the
 *  document's title, and a split with no headings has blanks). */
export function chapterTitle(c: Pick<Chapter, 'idx' | 'title'>): string {
  const t = c.title.trim();
  return t || `Chapter ${c.idx + 1}`;
}

export type ChapterState = 'reading' | 'narrated' | 'part' | 'none';

export function chapterState(
  idx: number,
  current: number,
  n: ChapterNarration | undefined,
): ChapterState {
  if (idx === current) return 'reading';
  if (!n || n.chunks === 0 || n.narrated === 0) return 'none';
  return n.narrated >= n.chunks ? 'narrated' : 'part';
}

export const STATE_LABEL: Record<ChapterState, string> = {
  reading: 'Reading now',
  narrated: 'Narrated',
  part: 'Part narrated',
  none: 'Not narrated',
};

/** True when something is left to record, so "Narrate the rest" has something to do. */
export function hasUnnarrated(list: readonly ChapterNarration[]): boolean {
  return list.some((n) => n.chunks > 0 && n.narrated < n.chunks);
}

/** The chapter after this one, or null at the end of the book. */
export function nextChapter(count: number, idx: number): number | null {
  return idx + 1 < count ? idx + 1 : null;
}
