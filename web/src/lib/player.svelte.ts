// The player: one document, one audio element, and the state the reading pane and the transport draw.
//
// Three things here are easy to get wrong, and each has a reason:
//  - The timeline is a prefix while a job runs, and every new length is a new immutable audio URL
//    (docs/API.md 4). So the audio source is swapped mid-listen, at the same position, without a gap.
//  - Speed is `playbackRate` and nothing else (AGENTS.md). Nothing in here writes audio.
//  - The highlight follows `audio.currentTime` on animation frames, not on `timeupdate`, which fires about
//    four times a second and would make the pill visibly lag a fast reader.

import { api, messageOf, type Doc, type Job, type Timeline } from './api.ts';
import { nextChapter } from './chapters.ts';
import { buildLayout, type Paragraph } from './layout.ts';
import {
  byteToIndex,
  firstWordOfChunk,
  wordAtPosition,
  wordAtTime,
  CHUNK,
  INDEX,
  START_MS,
  type Word,
} from './timeline.ts';

const POLL_MS = 1000;
const SAVE_MS = 5000;

export const RATES = [0.75, 1, 1.25, 1.5, 1.75, 2] as const;

export class Player {
  // Large, replaced whole and never mutated: `raw` keeps Svelte from wrapping tens of thousands of words in
  // proxies.
  doc = $state.raw<Doc | null>(null);
  words = $state.raw<Word[]>([]);
  paragraphs = $state.raw<Paragraph[]>([]);
  job = $state.raw<Job | null>(null);

  loading = $state(true);
  error = $state('');
  chunks = $state(0);
  narrated = $state(0);
  ready = $state(false);
  /** True once any narrated audio is loaded, so the transport can tell "nothing yet" from "paused". */
  hasAudio = $state(false);

  /** Index into `words` of the word being read, or -1 before the first. */
  current = $state(-1);
  playing = $state(false);
  /** The audio ran out while more is still being narrated; it resumes by itself when more arrives. */
  waiting = $state(false);
  rate = $state(1);
  positionMs = $state(0);
  durationMs = $state(0);
  /** The voice being heard, and the one just asked for while its first sentences are still being recorded. */
  voice = $state('');
  /** The chapter on screen. A chapter is one timeline and one audio file (docs/API.md 4). */
  chapter = $state(0);
  switchingTo = $state<string | null>(null);

  private id = '';
  private map: Uint32Array = new Uint32Array(1);
  private audio = new Audio();
  private src = '';
  private resumeMs: number | null = null;
  private playWhenReady = false;
  private poll: ReturnType<typeof setTimeout> | null = null;
  private saver: ReturnType<typeof setInterval> | null = null;
  private frame = 0;
  private lastSaved = '';
  // Set when the route is left. A fetch cannot be cancelled once it is on its way, so every continuation
  // checks this before it touches the audio, the layout or the poll timer.
  private destroyed = false;
  // Bumped whenever the chapter changes, so a fetch for the chapter she just left cannot draw into the new one.
  private epoch = 0;

  constructor() {
    this.audio.preload = 'auto';
    this.audio.addEventListener('play', () => {
      this.playing = true;
      this.waiting = false;
      this.tick();
      this.saver ??= setInterval(() => this.save(), SAVE_MS);
    });
    this.audio.addEventListener('pause', () => {
      this.playing = false;
      cancelAnimationFrame(this.frame);
      if (this.saver) clearInterval(this.saver);
      this.saver = null;
      this.save();
    });
    this.audio.addEventListener('ended', () => {
      // Out of audio is not out of book: with a job still running, wait for the next piece. With no job
      // behind it the chapter is a recorded prefix somebody left half done, so ask for the rest rather than
      // sit on it: the transport offers no Listen button once there is any audio.
      if (!this.ready) {
        this.waiting = true;
        if (!this.poll && this.chunks > 0) void this.narrate();
      }
      // A chapter finished: carry on into the next, narrating it first if it has nothing yet.
      else {
        const next = nextChapter(this.doc?.chapters.length ?? 0, this.chapter);
        if (next !== null) void this.openChapter(next, true);
      }
    });
    this.audio.addEventListener('durationchange', () => {
      if (Number.isFinite(this.audio.duration)) this.durationMs = this.audio.duration * 1000;
    });
  }

  async open(id: string) {
    this.id = id;
    this.loading = true;
    this.error = '';
    try {
      const doc = await api.getDocument(id);
      if (this.destroyed) return;
      this.doc = doc;
      this.voice = doc.voice;
      this.map = byteToIndex(doc.text);
      // Open where she left off, which may not be the first chapter.
      const saved = doc.progress?.chapter ?? 0;
      this.chapter = saved < doc.chapters.length ? saved : 0;
      const timeline = await api.getTimeline(id, this.chapter);
      if (this.destroyed) return;
      // Before the audio loads, so the load starts where the listener left off and does not start at zero.
      this.restore(timeline.words);
      this.apply(timeline, false);
    } catch (e) {
      if (!this.destroyed) this.error = messageOf(e);
    } finally {
      this.loading = false;
    }
  }

  /** Starts narration, and playback as soon as the first sentences exist. */
  async narrate() {
    this.error = '';
    try {
      const { job } = await api.narrate(this.id, {
        voice: this.voice || undefined,
        chapter: this.chapter,
      });
      if (this.destroyed) return;
      this.job = job;
      this.playWhenReady = true;
      this.watch();
    } catch (e) {
      if (!this.destroyed) this.error = messageOf(e);
    }
  }

  /**
   * Asks for the document in another voice. The old audio keeps playing until the new voice has recorded
   * far enough to take over from where she is, then the source is swapped at that position (see `apply`).
   * Nothing is discarded: the old recordings stay, so going back costs nothing (D10, D30).
   */
  async setVoice(voice: string) {
    if (!voice || voice === this.voice || voice === this.switchingTo) return;
    this.error = '';
    try {
      const { job } = await api.narrate(this.id, {
        voice,
        model: this.doc?.model,
        chapter: this.chapter,
      });
      if (this.destroyed) return;
      this.switchingTo = voice;
      this.job = job;
      // Carry on only if she was listening: choosing a voice while paused must not start the audio.
      this.playWhenReady = this.playing;
      this.watch();
    } catch (e) {
      if (!this.destroyed) this.error = messageOf(e);
    }
  }

  /**
   * Moves to another chapter: its own timeline, its own audio. With `play`, it starts as soon as there is
   * something to hear, and narrates the chapter first if nobody has. Without it, it waits for a tap.
   */
  async openChapter(n: number, play = false) {
    const count = this.doc?.chapters.length ?? 0;
    if (n === this.chapter || n < 0 || n >= count) return;
    const epoch = ++this.epoch;
    this.chapter = n;
    // Everything of the old chapter goes: its audio, its words, its job and the poll watching it.
    if (this.poll) clearTimeout(this.poll);
    this.poll = null;
    this.audio.pause();
    this.audio.removeAttribute('src');
    this.audio.load();
    this.src = '';
    this.job = null;
    this.switchingTo = null;
    this.hasAudio = false;
    this.ready = false;
    this.waiting = false;
    this.playing = false;
    this.words = [];
    this.paragraphs = [];
    this.current = -1;
    this.positionMs = 0;
    this.durationMs = 0;
    this.resumeMs = null;
    this.playWhenReady = play;
    this.error = '';
    window.scrollTo({ top: 0 });
    try {
      const timeline = await api.getTimeline(this.id, n, this.voice);
      if (this.destroyed || epoch !== this.epoch) return;
      this.apply(timeline, play);
      // Not `narrated === 0`: a chapter that is only partly recorded — a job that stopped midway, or a
      // "narrate the rest" still running — plays its prefix and then ends, and nothing would ask for more.
      // A chapter with nothing speakable in it has no audio to end, and narrate() would be refused, so it is
      // left alone.
      if (play && timeline.chunks > 0 && !timeline.ready) await this.narrate();
    } catch (e) {
      if (!this.destroyed && epoch === this.epoch) this.error = messageOf(e);
    }
  }

  /** Narrates every chapter that is not recorded yet, in the voice she is hearing. */
  async narrateRest() {
    this.error = '';
    try {
      const { job } = await api.narrate(this.id, { voice: this.voice || undefined });
      if (this.destroyed) return;
      this.job = job;
      this.watch();
    } catch (e) {
      if (!this.destroyed) this.error = messageOf(e);
    }
  }

  toggle() {
    if (!this.src) return;
    if (this.audio.paused) void this.audio.play().catch(() => (this.playing = false));
    else this.audio.pause();
  }

  seekWord(i: number) {
    const w = this.words[i];
    if (!w || !this.src) return;
    this.seekMs(w[START_MS]);
  }

  seekMs(ms: number) {
    if (!this.src) return;
    const clamped = Math.max(0, Math.min(ms, this.durationMs || ms));
    this.audio.currentTime = clamped / 1000;
    this.positionMs = clamped;
    this.current = wordAtTime(this.words, clamped);
    this.save();
  }

  /**
   * Previous or next sentence. Going back from the middle of a sentence returns to its start first, as a
   * music player's back button does, and only a second press goes to the sentence before.
   */
  sentence(direction: 1 | -1) {
    const w = this.words[this.current];
    if (!w) return;
    let target = w[CHUNK] + direction;
    if (direction === -1 && w[INDEX] > 0) target = w[CHUNK];
    const i = firstWordOfChunk(this.words, Math.max(0, target));
    if (i >= 0) this.seekWord(i);
  }

  skip(deltaMs: number) {
    this.seekMs(this.audio.currentTime * 1000 + deltaMs);
  }

  setRate(rate: number) {
    this.rate = rate;
    // Both: a new `src` resets `playbackRate` to the default, so the default has to hold the choice too.
    this.audio.defaultPlaybackRate = rate;
    this.audio.playbackRate = rate;
  }

  destroy() {
    this.destroyed = true;
    this.save();
    cancelAnimationFrame(this.frame);
    if (this.poll) clearTimeout(this.poll);
    if (this.saver) clearInterval(this.saver);
    this.audio.pause();
    this.audio.removeAttribute('src');
    this.audio.load();
  }

  /** Takes a timeline in. `autoplay` is true when this is the audio the listener asked for. */
  private apply(t: Timeline, autoplay: boolean) {
    if (this.switchingTo && !this.takeOver(t)) return;
    this.chunks = t.chunks;
    this.narrated = t.narrated;
    this.ready = t.ready;
    // A timeline of the same length is the same timeline; do not rebuild tens of thousands of spans for it.
    // No paragraphs is the exception: a document nobody has narrated yet has no words at all, and the text
    // still has to be on screen before its first sentence exists.
    if (t.words.length !== this.words.length || this.paragraphs.length === 0) {
      this.words = t.words;
      this.paragraphs = this.layout(t.words);
    }
    if (t.audio && t.audio !== this.src) this.load(t.audio, autoplay);
  }

  /** The text of the chapter on screen, with the timeline's words in it. */
  private layout(words: Word[]) {
    const c = this.doc!.chapters[this.chapter];
    return buildLayout(this.doc!.text, words, this.map, c ? [c.start, c.end] : undefined);
  }

  /**
   * A timeline of the voice just asked for. It takes over once it reaches the word she is on, and the audio
   * then continues from that same word; until then the old voice plays on. Returns whether to go on applying.
   */
  private takeOver(t: Timeline): boolean {
    const here = this.words[this.current];
    // Another voice may split a sentence into other words, so fall back to the start of her sentence.
    let at = t.words.length > 0 ? 0 : -1;
    if (here) {
      at = wordAtPosition(t.words, here[CHUNK], here[INDEX]);
      if (at < 0) at = firstWordOfChunk(t.words, here[CHUNK]);
    }
    // Not there yet. A finished job that still does not reach her (nothing speakable) takes over anyway.
    if (at < 0 && this.job?.state !== 'done') return false;
    this.voice = this.switchingTo!;
    this.switchingTo = null;
    // A new voice is a new set of timings even when there are as many words as before.
    this.words = t.words;
    this.paragraphs = this.layout(t.words);
    if (at >= 0) {
      this.resumeMs = t.words[at]![START_MS];
      this.current = at;
    }
    return true;
  }

  private load(url: string, autoplay: boolean) {
    const at = this.resumeMs ?? this.audio.currentTime * 1000;
    const carryOn = this.playing || this.waiting || (autoplay && this.playWhenReady);
    this.resumeMs = null;
    this.src = url;
    this.hasAudio = true;
    this.audio.src = url;
    this.audio.defaultPlaybackRate = this.rate;
    this.audio.playbackRate = this.rate;
    this.audio.addEventListener(
      'loadedmetadata',
      () => {
        this.audio.currentTime = at / 1000;
        this.positionMs = at;
        this.current = wordAtTime(this.words, at);
        if (carryOn) {
          this.playWhenReady = false;
          // A play() outside the tap that asked for it can be refused (iOS); then it simply waits paused.
          void this.audio.play().catch(() => (this.playing = false));
        }
      },
      { once: true },
    );
  }

  /** Where the listener left off, as a pending seek that the first audio load applies. */
  private restore(words: readonly Word[]) {
    const p = this.doc?.progress;
    if (!p) return;
    const i = wordAtPosition(words, p.chunk, p.word);
    if (i < 0) return;
    this.current = i;
    this.resumeMs = words[i]![START_MS];
    this.positionMs = this.resumeMs;
  }

  /** Polls the job and refreshes the timeline whenever more sentences are ready. */
  private watch() {
    if (this.poll) clearTimeout(this.poll);
    const epoch = this.epoch;
    const step = async () => {
      this.poll = null;
      // Checked on the way in and again on the way out: a poll already in flight when the route is left
      // would otherwise re-arm the timer and keep asking for a page nobody is on until the job ends.
      if (this.destroyed) return;
      try {
        const job = await api.getJob(this.job!.id);
        if (this.destroyed || epoch !== this.epoch) return;
        const grew = job.done !== this.job!.done || job.state === 'done';
        this.job = job;
        if (grew) {
          const timeline = await api.getTimeline(
            this.id,
            this.chapter,
            this.switchingTo ?? this.voice,
          );
          if (this.destroyed || epoch !== this.epoch) return;
          this.apply(timeline, true);
        }
        if (job.state === 'queued' || job.state === 'running')
          this.poll = setTimeout(step, POLL_MS);
        else if (job.state === 'failed') {
          this.switchingTo = null;
          this.error = job.last_error || 'Narration failed. Try again.';
        }
      } catch (e) {
        // A poll that failed leaves no job to follow, so a voice that was waiting to take over never will. Clear
        // it, or the chip keeps promising it and `setVoice` refuses to try the same one again.
        this.switchingTo = null;
        if (!this.destroyed) this.error = messageOf(e);
      }
    };
    this.poll = setTimeout(step, 0);
  }

  private tick = () => {
    const ms = this.audio.currentTime * 1000;
    this.positionMs = ms;
    const i = wordAtTime(this.words, ms);
    if (i !== this.current) this.current = i;
    if (!this.audio.paused) this.frame = requestAnimationFrame(this.tick);
  };

  private save() {
    const w = this.words[this.current];
    if (!w || !this.id) return;
    const key = `${w[CHUNK]}:${w[INDEX]}`;
    if (key === this.lastSaved) return;
    this.lastSaved = key;
    // Progress is a convenience: a failed save must never interrupt the listener.
    api.saveProgress(this.id, w[CHUNK], w[INDEX]).catch(() => (this.lastSaved = ''));
  }
}
