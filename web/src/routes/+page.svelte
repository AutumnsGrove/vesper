<script lang="ts">
  import { onMount } from 'svelte';
  import { goto } from '$app/navigation';
  import { resolve } from '$app/paths';
  import { api, messageOf, type DocumentSummary } from '#lib/api.ts';

  type Tab = 'text' | 'link' | 'file';

  let tab = $state<Tab>('text');
  let title = $state('');
  let text = $state('');
  let busy = $state(false);
  let error = $state('');
  let recent = $state<DocumentSummary[]>([]);
  let loaded = $state(false);

  onMount(async () => {
    try {
      recent = (await api.listDocuments()).documents;
    } catch (e) {
      error = messageOf(e);
    } finally {
      loaded = true;
    }
  });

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
</script>

<svelte:head>
  <title>Vesper</title>
  <meta name="description" content="A book that reads to you, and shows you where it is." />
</svelte:head>

<main>
  <h1 class="wordmark">Vesper</h1>

  <section aria-labelledby="add">
    <h2 id="add">Add something</h2>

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
      <textarea id="text" bind:value={text} rows="9" placeholder="Paste what you want to hear."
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
      <p class="soon">Links arrive soon. For now, paste the text of the page.</p>
    {:else}
      <p class="soon">Files arrive soon. For now, paste the text.</p>
    {/if}
  </section>

  <section aria-labelledby="recent">
    <h2 id="recent">Recent</h2>
    {#if !loaded}
      <p class="hint" role="status">Looking for your documents.</p>
    {:else if recent.length === 0}
      <p class="hint">Nothing here yet. Add some text above and it will wait for you.</p>
    {:else}
      <ul>
        {#each recent as doc (doc.id)}
          <li>
            <a href={resolve('/read/[id]', { id: doc.id })}>
              <span class="name">{doc.title}</span>
              <span class="meta">{doc.word_count.toLocaleString()} words</span>
            </a>
          </li>
        {/each}
      </ul>
    {/if}
  </section>
</main>

<style>
  main {
    max-width: 32rem;
    margin: 0 auto;
    padding: 1.5rem var(--gutter) 4rem;
    display: grid;
    gap: 2rem;
  }

  .wordmark {
    font-family: var(--accent-face);
    font-weight: 400;
    font-size: 2.25rem;
    color: var(--text);
  }

  h2 {
    font-family: var(--ui);
    font-size: 1.25rem;
    font-weight: 600;
    margin-bottom: 1rem;
  }

  section {
    display: grid;
    gap: 0.5rem;
  }

  .tabs {
    display: grid;
    grid-template-columns: repeat(3, 1fr);
    gap: 0.25rem;
    padding: 0.25rem;
    margin-bottom: 0.75rem;
    border-radius: 1rem;
    background: var(--panel);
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
    background: var(--panel);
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

  .hint,
  .soon {
    margin: 0;
    font-size: 0.875rem;
    color: var(--text-2);
  }

  .soon {
    padding: 2rem 0;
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

  ul {
    list-style: none;
    margin: 0;
    padding: 0;
  }

  li + li {
    border-top: 1px solid var(--line);
  }

  li a {
    display: grid;
    gap: 0.125rem;
    min-height: 3.5rem;
    padding: 0.75rem 0;
    color: var(--text);
    text-decoration: none;
  }

  .name {
    font-weight: 600;
  }

  .meta {
    font-size: 0.875rem;
    color: var(--text-2);
  }
</style>
