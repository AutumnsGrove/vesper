// How the voice picker words things. The catalogue gives ids and breaker states; people get names and
// plain sentences. The UI never names a machine (AGENTS.md), so a chain entry is only ever "the second one".

import type { Catalogue } from './api.ts';

// Kokoro's id convention: a language letter, a gender letter, an underscore, then the name (af_heart).
const LANGUAGES: Record<string, string> = {
  a: 'American',
  b: 'British',
  e: 'Spanish',
  f: 'French',
  h: 'Hindi',
  i: 'Italian',
  j: 'Japanese',
  p: 'Portuguese',
  z: 'Mandarin',
};

export interface VoiceInfo {
  id: string;
  name: string;
  /** "American, female", or empty for an id that does not follow the convention. */
  detail: string;
}

export function voiceInfo(id: string): VoiceInfo {
  const m = /^([a-z])([fm])_(.+)$/.exec(id);
  const language = m ? LANGUAGES[m[1]!] : undefined;
  if (!m || !language) return { id, name: titleCase(id), detail: '' };
  return { id, name: titleCase(m[3]!), detail: `${language}, ${m[2] === 'f' ? 'female' : 'male'}` };
}

function titleCase(s: string): string {
  return s
    .split(/[_\s]+/)
    .filter(Boolean)
    .map((w) => w[0]!.toUpperCase() + w.slice(1))
    .join(' ');
}

/** The voices to offer: the catalogue's, with the document's own and the default always present, so a box
 *  that is asleep still lets her keep what she has. The current voice comes first, then the default. */
export function offered(cat: Catalogue | undefined, current: string): VoiceInfo[] {
  const ids = [current, cat?.default_voice, ...(cat?.voices ?? [])];
  const seen = new Set<string>();
  const out: VoiceInfo[] = [];
  for (const id of ids) {
    if (!id || seen.has(id)) continue;
    seen.add(id);
    out.push(voiceInfo(id));
  }
  return out;
}

export function entryLabel(index: number): string {
  if (index === 0) return 'Voice box';
  if (index === 1) return 'Second voice box';
  return `Voice box ${index + 1}`;
}

export type EntryState = 'Online' | 'Asleep' | 'Recovering';

/** Open means the breaker is skipping it until a time; failures without that means it is on probation. */
export function entryState(e: Catalogue['entries'][number]): EntryState {
  if (e.open_until) return 'Asleep';
  return e.failures > 0 ? 'Recovering' : 'Online';
}

export function modelNote(cat: Catalogue): string {
  const price =
    cat.cost_per_audio_hour_usd === 0
      ? 'Free'
      : `About $${cat.cost_per_audio_hour_usd.toFixed(2)} per audio hour`;
  const timings = { word: 'word timings', char: 'approximate timings', none: 'no highlight' }[
    cat.timings
  ];
  return `${price} · ${timings}`;
}
