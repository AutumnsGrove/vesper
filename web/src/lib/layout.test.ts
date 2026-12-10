import assert from 'node:assert/strict';
import { describe, it } from 'node:test';
import { buildLayout, type Paragraph } from './layout.ts';
import { byteToIndex, type Word } from './timeline.ts';

// Words are found by whitespace so the offsets in a test are the text's own, and the sentence is the number
// of full stops seen so far, which is what the chunker does for plain prose.
function wordsOf(text: string, only?: (w: string) => boolean): Word[] {
  const out: Word[] = [];
  let chunk = 0;
  let index = 0;
  let ms = 0;
  for (const m of text.matchAll(/\S+/g)) {
    if (only && !only(m[0])) continue;
    out.push([m.index, m.index + m[0].length, ms, ms + 100, chunk, index++]);
    ms += 100;
    if (m[0].endsWith('.')) {
      chunk++;
      index = 0;
    }
  }
  return out;
}

function shape(paras: Paragraph[]): string[][] {
  return paras.map((p) => p.sentences.map((s) => s.parts.map((x) => x.text).join('')));
}

function layout(text: string, words: Word[]) {
  return buildLayout(text, words, byteToIndex(text));
}

describe('buildLayout', () => {
  it('draws every character of the text exactly once, in order', () => {
    const text = 'Call me Ishmael. Some years ago.\n\nIt is a way I have.';
    const paras = layout(text, wordsOf(text));
    const joined = paras
      .map((p) => p.sentences.map((s) => s.parts.map((x) => x.text).join('')).join(''))
      .join('\n\n');
    assert.equal(joined, text);
  });

  it('groups words into sentences and breaks paragraphs on blank lines', () => {
    const text = 'Call me. Go on.\n\nNext one.';
    assert.deepEqual(shape(layout(text, wordsOf(text))), [['Call me. ', 'Go on.'], ['Next one.']]);
  });

  it('numbers the sentences from the timeline and points words at their timeline index', () => {
    const text = 'Call me. Go on.';
    const [p] = layout(text, wordsOf(text));
    assert.deepEqual(
      p!.sentences.map((s) => s.chunk),
      [0, 1],
    );
    const spoken = p!.sentences.flatMap((s) => s.parts.filter((x) => x.word !== undefined));
    assert.deepEqual(
      spoken.map((x) => [x.text, x.word]),
      [
        ['Call', 0],
        ['me.', 1],
        ['Go', 2],
        ['on.', 3],
      ],
    );
  });

  it('keeps a heading nobody narrated as its own plain paragraph, before the first word', () => {
    const text = 'CHAPTER 1\n\nCall me.';
    const isBody = (w: string) => w === 'Call' || w === 'me.';
    const paras = layout(text, wordsOf(text, isBody));
    assert.deepEqual(shape(paras), [['CHAPTER 1'], ['Call me.']]);
    assert.equal(paras[0]!.sentences[0]!.chunk, -1);
    assert.equal(paras[1]!.sentences[0]!.chunk, 0);
  });

  it('shows the unnarrated tail when the timeline is a prefix', () => {
    const text = 'Call me. Go on.\n\nNot yet read aloud.';
    const prefix = wordsOf(text).slice(0, 2);
    const paras = layout(text, prefix);
    assert.deepEqual(shape(paras), [['Call me. ', 'Go on.'], ['Not yet read aloud.']]);
    // "Go on." shares the line but has no audio, so it must not be drawn as a narrated sentence.
    assert.deepEqual(
      paras.flatMap((p) => p.sentences.map((s) => s.chunk)),
      [0, -1, -1],
    );
  });

  it('draws the whole text as plain paragraphs when nothing is narrated', () => {
    const text = 'One line.\n\nTwo lines.';
    assert.deepEqual(shape(layout(text, [])), [['One line.'], ['Two lines.']]);
  });

  it('keeps an opening quote with the sentence it opens, across a paragraph break', () => {
    const text = 'He left.\n\n"Wait," she said.';
    const isWord = (w: string) => /^[A-Za-z]/.test(w) || w.startsWith('"');
    const paras = layout(text, wordsOf(text, isWord));
    assert.deepEqual(shape(paras), [['He left.'], ['"Wait," she said.']]);
  });

  it('is exact on non-ASCII text, where bytes and UTF-16 units differ', () => {
    const text = 'Café “bleu” ici. Voilà.';
    const enc = new TextEncoder();
    // Offsets are bytes, as the API sends them.
    const words: Word[] = [];
    let chunk = 0;
    let index = 0;
    for (const m of text.matchAll(/\S+/g)) {
      const start = enc.encode(text.slice(0, m.index)).length;
      words.push([
        start,
        start + enc.encode(m[0]).length,
        words.length * 100,
        words.length * 100 + 100,
        chunk,
        index++,
      ]);
      if (m[0].endsWith('.')) {
        chunk++;
        index = 0;
      }
    }
    assert.deepEqual(shape(layout(text, words)), [['Café “bleu” ici. ', 'Voilà.']]);
  });
});
