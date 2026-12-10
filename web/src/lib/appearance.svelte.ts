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
  // True while a save is on the wire, and how many have gone out, so a GET of the library's look cannot put an
  // older one back over it whether that save is still out or has only just finished.
  #saving = false;
  #saves = 0;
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
    // A save of the library's look can be on its way from the document that was open a moment ago, and this
    // answer may have been read before it landed. Counted before the request rather than judged when it
    // returns: by then the save can have finished, and the value read here is still the older one.
    const seq = this.#seq;
    const saves = this.#saves;
    try {
      const got = await api.getDocAppearance(id);
      if (this.docId !== id) return;
      if (got.own) this.own = got.appearance;
      else if (
        this.#seq === seq &&
        this.#saves === saves &&
        !this.#saving &&
        this.#pending === null
      ) {
        this.global = got.appearance;
      }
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
    this.#saves++;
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
