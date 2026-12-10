// The look currently drawn, shared by every screen. The library's look is loaded once; a document's own, if it
// has one, replaces it while that document is open. Edits show at once and are saved a moment later, so
// dragging a slider is one write rather than forty.

import { api, messageOf } from './api.ts';
import { DEFAULT_LOOK, type Look } from './appearance.ts';

const SAVE_DELAY_MS = 400;

class Appearance {
  global = $state<Look>(DEFAULT_LOOK);
  /** The open document's own look, or null when it follows the library's. */
  own = $state<Look | null>(null);
  docId = $state<string | null>(null);
  error = $state('');

  readonly effective = $derived(this.own ?? this.global);

  #timer: ReturnType<typeof setTimeout> | undefined;
  #pending: (() => Promise<unknown>) | null = null;
  // Set once this client has written the *library's* look. From then on the local library value is the newer
  // one, whatever a fetch that was already in the air when the write landed has to say. A document's own look is
  // a different scope: writing one says nothing about whether the library's is current, and treating it as if it
  // did left this client showing a stale library look, or — if the write landed before the first fetch answered
  // — the default, which the next edit of a library-following document then wrote over the saved one.
  #wroteGlobal = false;
  // Counts every change, edits and switch flips alike, so an answer sent before the state moved on can be told
  // from one that is still wanted.
  #seq = 0;
  // Counts changes to the open document's own look only. A library edit does not make the document's stored look
  // stale, so the two cannot share a counter: with one, dragging the library slider while a document's look was
  // loading threw that look away and the sheet then reported the document as following the library.
  #docSeq = 0;
  // Switch flips run one after another: a second click while the first request is still out has to be applied
  // after it, or the override the person turned off is created by the request that lands last.
  #switches: Promise<unknown> = Promise.resolve();

  async load() {
    try {
      const got = await api.getAppearance();
      // Same rule as openDoc: a library edit made while this was in the air is newer than the answer, and taking
      // the answer would then be final, because #wroteGlobal stops every later fetch from correcting it.
      if (!this.#wroteGlobal) this.global = got.appearance;
    } catch {
      // The default is a fine look. Drawing the page matters more than reporting that settings are away.
    }
  }

  async openDoc(id: string) {
    this.docId = id;
    this.own = null;
    // A change to this document's own look while the answer is in the air is newer than the answer.
    const docSeq = this.#docSeq;
    try {
      const got = await api.getDocAppearance(id);
      if (this.docId !== id) return;
      if (this.#docSeq !== docSeq) return;
      if (got.own) this.own = got.appearance;
      // The library's look is seeded from the server only until this client writes one. A save can still be on
      // its way from the document that was open a moment ago, and this answer may have been read before it
      // landed: taking it would put the older look back and the next edit would write that one out again. No
      // counter settles that race, because the answer is stale whether the save has finished or not — so the
      // rule is the simple one: what this client wrote to the library is newer than anything a fetch can tell
      // it. A document's own look does not make the library's stale, so that write does not count here.
      else if (!this.#wroteGlobal) this.global = got.appearance;
    } catch {
      // As above: the library's look stands.
    }
  }

  closeDoc() {
    void this.flush();
    this.docId = null;
    this.own = null;
  }

  /** Change one or more values of the look being edited: the document's if it has its own, else the library's. */
  edit(patch: Partial<Look>) {
    const next = { ...this.effective, ...patch };
    this.error = '';
    this.#seq++;
    if (this.own !== null && this.docId) {
      const id = this.docId;
      this.own = next;
      this.#docSeq++;
      this.#later(() => api.putDocAppearance(id, next));
    } else {
      this.global = next;
      this.#wroteGlobal = true;
      this.#later(() => api.putAppearance(next));
    }
  }

  /** The "Only for this document" switch. On gives the document a copy of what it shows; off lets it follow
   *  the library again, and the library's own look is untouched either way. The switch is taken as settled
   *  before the request goes rather than when it answers: otherwise a slider dragged while the request was in
   *  flight edited the look that had just stopped being the one on screen, and the answer then replaced the drag
   *  with the look that was sent. */
  setOwn(on: boolean): Promise<void> {
    // The document is taken from the click, not when the queued flip gets its turn: a flip that waited behind a
    // slow request must not be applied to whichever document happens to be open by then.
    const id = this.docId;
    if (!id) return Promise.resolve();
    const run = () => this.#setOwn(id, on);
    // Queued behind any flip still in flight, so On then Off ends with the override gone rather than created.
    this.#switches = this.#switches.then(run, run);
    return this.#switches as Promise<void>;
  }

  async #setOwn(id: string, on: boolean) {
    await this.flush();
    if (this.docId !== id) return;
    this.error = '';
    this.#docSeq++;
    if (!on) this.#wroteGlobal = true;
    const before = this.own;
    const mine = ++this.#seq;
    // What the doc is being given is what the sheet is showing right now.
    const look = this.effective;
    this.own = on ? look : null;
    try {
      const got = on ? await api.putDocAppearance(id, look) : await api.clearDocAppearance(id);
      // Left the document, or something was changed after this was sent: the answer is stale either way.
      if (this.docId !== id || this.#seq !== mine) return;
      if (on) this.own = got.appearance;
      else this.global = got.appearance;
    } catch (e) {
      // Only put the switch back if nothing has moved since: a slider dragged during a failed flip has already
      // written the newer look, and that one must stand.
      if (this.docId !== id || this.#seq !== mine) return;
      this.own = before;
      this.error = messageOf(e);
    }
  }

  #later(save: () => Promise<unknown>) {
    this.#pending = save;
    clearTimeout(this.#timer);
    this.#timer = setTimeout(() => void this.flush(), SAVE_DELAY_MS);
  }

  async flush() {
    clearTimeout(this.#timer);
    const save = this.#pending;
    this.#pending = null;
    if (!save) return;
    try {
      await save();
    } catch (e) {
      this.error = messageOf(e);
    }
  }
}

export const appearance = new Appearance();
