// Focus mode's one decision, as pure functions: which sentence is current, and which ones dim. Kept out of
// the component so the awkward cases (before the first word, a sentence that was never narrated, a timeline
// that has run out) are tested without a browser, like timeline.ts and layout.ts.

import { CHUNK, type Word } from './timeline.ts';

/** The sentence the playhead is in: the current word's sentence, or -1 before the first word. */
export function currentChunk(words: readonly Word[], current: number): number {
  return current >= 0 ? (words[current]?.[CHUNK] ?? -1) : -1;
}

/**
 * Whether focus mode dims a sentence. Nothing is current before the first word, so nothing is dimmed then;
 * once the playhead is in a sentence, every sentence but that one is, including text that has no audio yet.
 * After the last word the highlight stays on it (wordAtTime holds it), so the last sentence stays lit.
 */
export function isDimmed(chunk: number, focusChunk: number): boolean {
  return focusChunk >= 0 && chunk !== focusChunk;
}
