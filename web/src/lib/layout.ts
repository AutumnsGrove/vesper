// Turns a document's text and a timeline into what the reading pane draws: paragraphs of sentences of
// words. Pure, so the awkward cases (a heading nobody narrated, a quote that opens a paragraph, a timeline
// that stops halfway) are tested without a browser.
//
// The text is the one coordinate space (AGENTS.md), so everything between the words is still on screen:
// punctuation and spaces stay with the sentence they trail, a line that was not narrated is its own plain
// paragraph, and the unnarrated tail of a long chapter follows the last word.

import { END, START, CHUNK, type Word } from './timeline.ts';

/** A run of text, or a word that the highlight can land on (`word` indexes the timeline's words). */
export type Part = { text: string; word?: undefined } | { text: string; word: number };

export interface Sentence {
  /** The sentence number from the timeline, or -1 for text that has no audio yet. */
  chunk: number;
  parts: Part[];
}

export interface Paragraph {
  sentences: Sentence[];
}

/**
 * `range` is a chapter's span in bytes. Only that part of the text is drawn: a chapter's timeline has words
 * for it and nothing else, and the rest of the book would otherwise be dumped before the first word and after
 * the last as unnarrated text.
 */
export function buildLayout(
  text: string,
  words: readonly Word[],
  map: Uint32Array,
  range?: readonly [start: number, end: number],
): Paragraph[] {
  const out: Paragraph[] = [];
  let para: Sentence[] = [];
  let sentence = null as Sentence | null;
  let lead = '';
  const from = range ? map[range[0]]! : 0;
  const to = range ? map[range[1]]! : text.length;
  let cursor = from;

  const closeParagraph = () => {
    if (para.length > 0) out.push({ sentences: para });
    para = [];
    sentence = null;
  };
  const plain = (line: string) => {
    const t = line.trim();
    if (t) out.push({ sentences: [{ chunk: -1, parts: [{ text: t }] }] });
  };
  // The first line of a gap trails the sentence before it; with no sentence yet it is a line of its own.
  const trail = (line: string) => {
    if (sentence) {
      if (line) sentence.parts.push({ text: line });
    } else {
      plain(line);
    }
  };

  for (let i = 0; i < words.length; i++) {
    const w = words[i]!;
    const start = map[w[START]!]!;
    const end = map[w[END]!]!;
    const gap = text.slice(cursor, start);

    if (gap.includes('\n')) {
      const lines = gap.split('\n');
      trail(lines[0]!);
      closeParagraph();
      for (const middle of lines.slice(1, -1)) plain(middle);
      lead = lines[lines.length - 1]!;
    } else if (gap) {
      // Trailing punctuation and spaces stay with the sentence they follow; at the very start they lead.
      if (sentence) sentence.parts.push({ text: gap });
      else lead += gap;
    }

    if (!sentence || sentence.chunk !== w[CHUNK]) {
      sentence = { chunk: w[CHUNK]!, parts: [] };
      para.push(sentence);
    }
    if (lead) {
      sentence.parts.push({ text: lead });
      lead = '';
    }
    sentence.parts.push({ text: text.slice(start, end), word: i });
    cursor = end;
  }

  // The tail: whatever follows the last word, narrated or not.
  const lines = text.slice(cursor, to).split('\n');
  // Only punctuation and spaces trail the last narrated sentence. Words after them have no audio, so they
  // are a sentence of their own and do not take on the read tint of the one before.
  const first = lines[0]!;
  const punct = first.match(/^[^\p{L}\p{N}]*/u)![0];
  trail(punct);
  const rest = first.slice(punct.length);
  if (rest.trim()) {
    const unnarrated: Sentence = { chunk: -1, parts: [{ text: rest.trimEnd() }] };
    if (sentence) para.push(unnarrated);
    else out.push({ sentences: [unnarrated] });
  }
  closeParagraph();
  for (const line of lines.slice(1)) plain(line);
  return out;
}
