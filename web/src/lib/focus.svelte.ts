// Focus mode is a view, not a look: it belongs to this tab and is forgotten when the tab closes. sessionStorage
// rather than a server setting, because it is a mood and not a preference, and a stored one would make every
// device wake up dimmed (PLAN.md, D33).

const KEY = 'vesper.focus';

class Focus {
  active = $state(false);

  /** Read this tab's choice. Called on mount, so nothing touches storage during the static build. */
  load() {
    try {
      this.active = sessionStorage.getItem(KEY) === '1';
    } catch {
      // Storage blocked or absent: start plain. The mode still works for this page.
    }
  }

  toggle() {
    this.set(!this.active);
  }

  leave() {
    this.set(false);
  }

  private set(on: boolean) {
    this.active = on;
    try {
      sessionStorage.setItem(KEY, on ? '1' : '0');
    } catch {
      // As above: remembering is a convenience, not the mode itself.
    }
  }
}

export const focus = new Focus();
