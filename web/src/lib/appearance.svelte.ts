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
  // Counts edits, so a response that was sent before a slider moved cannot land on top of the newer look.
  #edits = 0;

  async load() {
    try {
      this.global = (await api.getAppearance()).appearance;
    } catch {
      // The default is a fine look. Drawing the page matters more than reporting that settings are away.
    }
  }

  async openDoc(id: string) {
    this.docId = id;
    this.own = null;
    try {
      const got = await api.getDocAppearance(id);
      if (this.docId !== id) return;
      if (got.own) this.own = got.appearance;
      else this.global = got.appearance;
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
    this.#edits++;
    if (this.own !== null && this.docId) {
      const id = this.docId;
      this.own = next;
      this.#later(() => api.putDocAppearance(id, next));
    } else {
      this.global = next;
      this.#later(() => api.putAppearance(next));
    }
  }

  /** The "Only for this document" switch. On gives the document a copy of what it shows; off lets it follow
   *  the library again, and the library's own look is untouched either way. The switch is taken as settled
   *  before the request goes rather than when it answers: otherwise a slider dragged while the request was in
   *  flight edited the look that had just stopped being the one on screen, and the answer then replaced the drag
   *  with the look that was sent. */
  async setOwn(on: boolean) {
    const id = this.docId;
    if (!id) return;
    await this.flush();
    if (this.docId !== id) return;
    this.error = '';
    const before = this.own;
    const edits = this.#edits;
    // What the doc is being given is what the sheet is showing right now.
    const look = this.effective;
    this.own = on ? look : null;
    try {
      const got = on ? await api.putDocAppearance(id, look) : await api.clearDocAppearance(id);
      // Left the document, or edited after this was sent: the answer is stale either way.
      if (this.docId !== id || this.#edits !== edits) return;
      if (on) this.own = got.appearance;
      else this.global = got.appearance;
    } catch (e) {
      if (this.docId !== id) return;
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
