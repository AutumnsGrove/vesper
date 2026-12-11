<script lang="ts">
  import { goto } from '$app/navigation';
  import { resolve } from '$app/paths';
  import { api, messageOf } from '#lib/api.ts';

  type Tab = 'text' | 'link' | 'file';

  let { dialog = $bindable() }: { dialog?: HTMLDialogElement } = $props();

  let tab = $state<Tab>('text');
  let title = $state('');
  let text = $state('');
  let link = $state('');
  let file = $state<File | null>(null);
  let busy = $state(false);
  let error = $state('');

  async function add(listen: boolean) {
    if (!text.trim() || busy) return;
    busy = true;
    error = '';
    try {
      const doc = await api.addText(text, title.trim());
      await goto(resolve('/read/[id]', { id: doc.id }), { state: { listen } });
    } catch (e) {
      error = messageOf(e);
      busy = false;
    }
  }

  async function addLink(listen: boolean) {
    if (!link.trim() || busy) return;
    busy = true;
    error = '';
    try {
      const doc = await api.addLink(link.trim());
      await goto(resolve('/read/[id]', { id: doc.id }), { state: { listen } });
    } catch (e) {
      error = messageOf(e);
      busy = false;
    }
  }

  async function addFile(listen: boolean) {
    if (!file || busy) return;
    busy = true;
    error = '';
    try {
      const doc = await api.addFile(file);
      await goto(resolve('/read/[id]', { id: doc.id }), { state: { listen } });
    } catch (e) {
      error = messageOf(e);
      busy = false;
    }
  }
</script>

<dialog bind:this={dialog} aria-labelledby="add-title">
  <div class="grip" aria-hidden="true"></div>
  <header>
    <h2 id="add-title">Add something</h2>
    <button class="close" aria-label="Close" onclick={() => dialog?.close()}>
      <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M6 6l12 12M18 6L6 18" /></svg>
    </button>
  </header>

  <div class="tabs" role="tablist" aria-label="What to add">
    {#each [['text', 'Text'], ['link', 'Link'], ['file', 'File']] as const as [id, label] (id)}
      <button
        role="tab"
        aria-selected={tab === id}
        class:on={tab === id}
        onclick={() => (tab = id)}
      >
        {label}
      </button>
    {/each}
  </div>

  {#if tab === 'text'}
    <label for="title">Title</label>
    <input id="title" bind:value={title} placeholder="Optional" autocomplete="off" />

    <label for="text">Text</label>
    <textarea id="text" bind:value={text} rows="8" placeholder="Paste what you want to hear."
    ></textarea>
    <p class="hint">Up to 4 MiB of text. Pasting the same text twice adds it once.</p>

    {#if error}<p class="error" role="alert">{error}</p>{/if}

    <div class="actions">
      <button class="quiet" disabled={!text.trim() || busy} onclick={() => add(false)}>
        Add only
      </button>
      <button class="primary" disabled={!text.trim() || busy} onclick={() => add(true)}>
        Add and listen
      </button>
    </div>
  {:else if tab === 'link'}
    <label for="link">Link</label>
    <input
      id="link"
      type="url"
      inputmode="url"
      bind:value={link}
      placeholder="https://example.com/an-article"
      autocomplete="off"
    />
    <p class="hint">
      One page at a time. The box keeps the words and drops the menus, the cookie banners and the
      footers, and takes the title from the page itself. Up to 5 MiB.
    </p>

    {#if error}<p class="error" role="alert">{error}</p>{/if}

    <div class="actions">
      <button class="quiet" disabled={!link.trim() || busy} onclick={() => addLink(false)}>
        Add only
      </button>
      <button class="primary" disabled={!link.trim() || busy} onclick={() => addLink(true)}>
        Add and listen
      </button>
    </div>
  {:else}
    <label for="file">File</label>
    <input
      id="file"
      type="file"
      accept=".epub,.md,.markdown,.txt,application/epub+zip,text/plain,text/markdown"
      onchange={(e) => (file = (e.currentTarget as HTMLInputElement).files?.[0] ?? null)}
    />
    <p class="hint">
      An epub arrives with its chapters, so the contents list is the book's own. A markdown file's
      headings become its chapters. Up to 25 MiB.
    </p>

    {#if error}<p class="error" role="alert">{error}</p>{/if}

    <div class="actions">
      <button class="quiet" disabled={!file || busy} onclick={() => addFile(false)}>
        Add only
      </button>
      <button class="primary" disabled={!file || busy} onclick={() => addFile(true)}>
        Add and listen
      </button>
    </div>
  {/if}
</dialog>

<style>
  /* A sheet on a phone, a card on anything wider. The dialog's own backdrop dims the library behind it. */
  dialog {
    width: min(100%, 32rem);
    max-width: none;
    max-height: 92dvh;
    margin: auto auto 0;
    padding: 0.5rem var(--gutter) 1.5rem;
    border: 0;
    border-radius: 1.75rem 1.75rem 0 0;
    background: var(--panel);
    color: var(--text);
    overflow-y: auto;
  }

  dialog[open] {
    display: grid;
    gap: 0.5rem;
    align-content: start;
  }

  dialog::backdrop {
    background: oklch(0.1 0.03 295 / 0.6);
  }

  @media (min-width: 40rem) {
    dialog {
      margin: auto;
      border-radius: 1.75rem;
      padding-top: 1.5rem;
    }
    .grip {
      display: none;
    }
  }

  .grip {
    width: 2.25rem;
    height: 0.25rem;
    margin: 0 auto 0.5rem;
    border-radius: 999px;
    background: var(--line);
  }

  header {
    display: flex;
    align-items: center;
    justify-content: space-between;
  }

  h2 {
    font-family: var(--ui);
    font-size: 1.25rem;
    font-weight: 600;
  }

  .close {
    width: var(--target);
    height: var(--target);
    display: grid;
    place-items: center;
    margin-right: -0.5rem;
    border: 0;
    background: transparent;
  }

  .close svg {
    width: 1.375rem;
    height: 1.375rem;
    fill: none;
    stroke: var(--text);
    stroke-width: 2;
    stroke-linecap: round;
  }

  .tabs {
    display: grid;
    grid-template-columns: repeat(3, 1fr);
    gap: 0.25rem;
    padding: 0.25rem;
    margin-bottom: 0.5rem;
    border-radius: 1rem;
    background: var(--bg);
  }

  .tabs button {
    min-height: var(--target);
    border: 0;
    border-radius: 0.75rem;
    background: transparent;
    color: var(--text-2);
    font-weight: 500;
  }

  .tabs button.on {
    background: var(--pill);
    color: var(--pill-ink);
    font-weight: 600;
  }

  label {
    margin-top: 0.5rem;
    font-size: 0.875rem;
    font-weight: 500;
  }

  input,
  textarea {
    width: 100%;
    padding: 0.75rem 1rem;
    border: 1px solid var(--line);
    border-radius: 0.75rem;
    background: var(--bg);
  }

  input {
    min-height: var(--target);
  }

  textarea {
    font-family: var(--reading);
    font-size: 1.0625rem;
    line-height: 1.6;
    resize: vertical;
  }

  .hint {
    margin: 0;
    font-size: 0.875rem;
    color: var(--text-2);
  }

  .error {
    margin: 0;
    color: var(--danger);
    font-size: 0.9375rem;
  }

  .actions {
    display: grid;
    grid-template-columns: 1fr 1.4fr;
    gap: 0.75rem;
    margin-top: 0.75rem;
  }

  .actions button {
    min-height: 3.25rem;
    border-radius: 999px;
    font-weight: 600;
  }

  .quiet {
    border: 1px solid var(--line);
    background: transparent;
  }

  .primary {
    border: 0;
    background: var(--pill);
    color: var(--pill-ink);
  }

  .actions button:disabled {
    opacity: 0.45;
    cursor: not-allowed;
  }
</style>
