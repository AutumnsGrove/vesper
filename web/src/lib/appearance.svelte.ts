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
  // True while a save is on the wire, so a GET of the library's look cannot put an older one back over it.
  #saving = false;
  // Counts every change, edits and switch flips alike, so an answer sent before the state moved on can be told
  // from one that is still wanted.
  #seq = 0;
  // Switch flips run one after another: a second click while the first request is still out has to be applied
  // after it, or the override the person turned off is created by the request that lands last.
  #switches: Promise<unknown> = Promise.resolve();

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
      // A save of the library's look can still be on its way from the document that was open a moment ago. This
      // answer was read before it landed, so taking it would put the older look back and the next edit would
      // write that one out.
      else if (!this.#saving && this.#pending === null) this.global = got.appearance;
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
  setOwn(on: boolean): Promise<void> {
    // Queued behind any flip still in flight, so On then Off ends with the override gone rather than created.
    const run = () => this.#setOwn(on);
    this.#switches = this.#switches.then(run, run);
    return this.#switches as Promise<void>;
  }

  async #setOwn(on: boolean) {
    const id = this.docId;
    if (!id) return;
    await this.flush();
    if (this.docId !== id) return;
    this.error = '';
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
    this.#saving = true;
    try {
      await save();
    } catch (e) {
      this.error = messageOf(e);
    } finally {
      this.#saving = false;
    }
  }
}

export const appearance = new Appearance();
