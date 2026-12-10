import assert from 'node:assert/strict';
import { describe, it } from 'node:test';
import type { Catalogue } from './api.ts';
import { entryLabel, entryState, modelNote, offered, voiceInfo } from './voices.ts';

const cat: Catalogue = {
  id: 'kokoro-82m',
  timings: 'word',
  cost_per_audio_hour_usd: 0,
  default_voice: 'af_heart',
  voices: ['af_bella', 'af_heart', 'bm_george'],
  entries: [],
};

describe('voiceInfo', () => {
  it('reads the language and gender out of a Kokoro id', () => {
    assert.deepEqual(voiceInfo('af_heart'), {
      id: 'af_heart',
      name: 'Heart',
      detail: 'American, female',
    });
    assert.equal(voiceInfo('bm_george').detail, 'British, male');
  });

  it('shows an id it does not understand as a name with no detail', () => {
    assert.deepEqual(voiceInfo('narrator_one'), {
      id: 'narrator_one',
      name: 'Narrator One',
      detail: '',
    });
    assert.equal(voiceInfo('xf_zed').detail, '');
  });
});

describe('offered', () => {
  it('puts the current voice first, the default next, and lists nothing twice', () => {
    assert.deepEqual(
      offered(cat, 'bm_george').map((v) => v.id),
      ['bm_george', 'af_heart', 'af_bella'],
    );
  });

  it('still offers what she has when no box could say what exists', () => {
    assert.deepEqual(
      offered(undefined, 'am_adam').map((v) => v.id),
      ['am_adam'],
    );
    assert.deepEqual(
      offered({ ...cat, voices: [] }, 'af_heart').map((v) => v.id),
      ['af_heart'],
    );
  });
});

describe('the chain', () => {
  it('labels boxes by position, never by name', () => {
    assert.equal(entryLabel(0), 'Voice box');
    assert.equal(entryLabel(1), 'Second voice box');
    assert.equal(entryLabel(2), 'Voice box 3');
  });

  it('says asleep for an open breaker and recovering for failures short of one', () => {
    const e = { name: 'h:1', failures: 0, open_until: null, last_error: '' };
    assert.equal(entryState(e), 'Online');
    assert.equal(entryState({ ...e, failures: 2 }), 'Recovering');
    assert.equal(
      entryState({ ...e, failures: 3, open_until: '2026-12-10T00:00:00.000Z' }),
      'Asleep',
    );
  });

  it('describes price and timings', () => {
    assert.equal(modelNote(cat), 'Free · word timings');
    assert.equal(
      modelNote({ ...cat, cost_per_audio_hour_usd: 0.05, timings: 'char' }),
      'About $0.05 per audio hour · approximate timings',
    );
  });
});
