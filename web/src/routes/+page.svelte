<script lang="ts">
  import { onMount } from 'svelte';
  import { resolve } from '$app/paths';
  import { api, messageOf, type DocumentSummary } from '#lib/api.ts';
  import AddSheet from '#lib/AddSheet.svelte';
  import {
    FILTERS,
    continueWith,
    everyPage,
    coverHue,
    coverLetter,
    metaLine,
    readFraction,
    visible,
    type Filter,
  } from '#lib/library.ts';

  let docs = $state<DocumentSummary[]>([]);
  let loaded = $state(false);
  let error = $state('');
  let filter = $state<Filter>('all');
  let query = $state('');
  let searching = $state(false);
  let sheet = $state<HTMLDialogElement>();
  let search = $state<HTMLInputElement>();

  onMount(async () => {
    try {
      // Every page, not the first fifty: search, the pills and Continue all rank against the whole shelf.
      docs = await everyPage(async (cursor) => {
        const page = await api.listDocuments(cursor ?? undefined);
        return { items: page.documents, next: page.next_cursor };
      });
    } catch (e) {
      error = messageOf(e);
    } finally {
      loaded = true;
    }
  });

  const resume = $derived(continueWith(docs));
  // Continue is shown only on the plain shelf, and there the document is not listed a second time.
  const showResume = $derived(resume !== null && filter === 'all' && query.trim() === '');
  const shown = $derived(
    visible(docs, filter, query).filter((d) => !(showResume && d.id === resume?.id)),
  );

  function toggleSearch() {
    searching = !searching;
    if (searching) queueMicrotask(() => search?.focus());
    else query = '';
  }

  const tint = (id: string) => `--hue: ${coverHue(id)}`;
</script>

<svelte:head>
  <title>Library · Vesper</title>
  <meta name="description" content="A book that reads to you, and shows you where it is." />
</svelte:head>

<main>
  <header>
    <h1>Library</h1>
    <button class="icon" aria-label="Search" aria-pressed={searching} onclick={toggleSearch}>
      <svg viewBox="0 0 24 24" aria-hidden="true">
        <circle cx="11" cy="11" r="6.5" /><path d="M16 16l4.5 4.5" />
      </svg>
    </button>
    <button class="add" aria-label="Add something" onclick={() => sheet?.showModal()}>
      <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M12 5v14M5 12h14" /></svg>
    </button>
  </header>

  {#if searching}
    <input
      class="search"
      type="search"
      bind:this={search}
      bind:value={query}
      placeholder="Search your library"
      aria-label="Search your library"
      autocomplete="off"
    />
  {/if}

  <div class="pills" role="group" aria-label="Show">
    {#each FILTERS as f (f.id)}
      <button
        aria-pressed={filter === f.id}
        class:on={filter === f.id}
        onclick={() => (filter = f.id)}
      >
        {f.label}
      </button>
    {/each}
  </div>

  {#if error}
    <p class="note error" role="alert">{error}</p>
  {:else if !loaded}
    <p class="note" role="status">Looking for your documents.</p>
  {:else if docs.length === 0}
    <div class="empty">
      <p>Nothing here yet. Add some text and it will wait for you.</p>
      <button class="primary" onclick={() => sheet?.showModal()}>Add something</button>
    </div>
  {:else}
    {#if resume && showResume}
      <section class="continue" aria-labelledby="continue">
        <div class="cover" style={tint(resume.id)} aria-hidden="true">
          {coverLetter(resume.title)}
        </div>
        <div class="body">
          <p id="continue" class="eyebrow">Continue</p>
          <h2>{resume.title}</h2>
          <p class="meta">{metaLine(resume)}</p>
          <div class="foot">
            <div class="bar" aria-hidden="true">
              <span style="width: {readFraction(resume) * 100}%"></span>
            </div>
            <a class="resume" href={resolve('/read/[id]', { id: resume.id })}>
              <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M8 5v14l11-7z" /></svg>
              Resume
            </a>
          </div>
        </div>
      </section>
    {/if}

    {#if shown.length === 0 && !showResume}
      <p class="note">Nothing matches that. Try another filter or clear the search.</p>
    {:else}
      <ul>
        {#each shown as doc (doc.id)}
          <li>
            <a href={resolve('/read/[id]', { id: doc.id })}>
              <span class="cover small" style={tint(doc.id)} aria-hidden="true">
                {coverLetter(doc.title)}
              </span>
              <span class="text">
                <span class="name">{doc.title}</span>
                <span class="meta">{metaLine(doc)}</span>
                {#if doc.progress}
                  <span class="bar" aria-hidden="true">
                    <span style="width: {readFraction(doc) * 100}%"></span>
                  </span>
                {/if}
              </span>
            </a>
          </li>
        {/each}
      </ul>
    {/if}
  {/if}
</main>

<AddSheet bind:dialog={sheet} />

<style>
  main {
    max-width: 36rem;
    margin: 0 auto;
    padding: 1.25rem var(--gutter) 4rem;
    display: grid;
    gap: 1.25rem;
    align-content: start;
  }

  header {
    display: flex;
    align-items: center;
    gap: 0.25rem;
  }

  h1 {
    flex: 1;
    font-family: var(--accent-face);
    font-weight: 400;
    font-size: 2.25rem;
  }

  .icon,
  .add {
    width: var(--target);
    height: var(--target);
    display: grid;
    place-items: center;
    border: 0;
    background: transparent;
  }

  .add {
    width: 3rem;
    height: 3rem;
    margin-left: 0.5rem;
    border-radius: 50%;
    background: var(--pill);
  }

  svg {
    width: 1.5rem;
    height: 1.5rem;
    fill: none;
    stroke: var(--text);
    stroke-width: 2;
    stroke-linecap: round;
    stroke-linejoin: round;
  }

  .add svg {
    stroke: var(--pill-ink);
  }

  .search {
    width: 100%;
    min-height: var(--target);
    padding: 0.5rem 1rem;
    border: 1px solid var(--line);
    border-radius: 999px;
    background: var(--panel);
  }

  .pills {
    display: flex;
    gap: 0.5rem;
    overflow-x: auto;
    scrollbar-width: none;
    /* The ring of a focused pill is not clipped by the scroller */
    padding: 0.25rem;
    margin: -0.25rem;
  }

  .pills button {
    flex: none;
    min-height: var(--target);
    padding: 0 1.25rem;
    border: 1px solid var(--line);
    border-radius: 999px;
    background: transparent;
    font-weight: 500;
  }

  .pills button.on {
    border-color: transparent;
    background: var(--text);
    color: var(--bg);
    font-weight: 600;
  }

  .note {
    margin: 0;
    color: var(--text-2);
  }

  .error {
    color: var(--danger);
  }

  .empty {
    display: grid;
    gap: 1rem;
    justify-items: start;
    color: var(--text-2);
  }

  .empty p {
    margin: 0;
  }

  .primary {
    min-height: 3.25rem;
    padding: 0 1.75rem;
    border: 0;
    border-radius: 999px;
    background: var(--pill);
    color: var(--pill-ink);
    font-weight: 600;
  }

  /* The cover is a letter on a tint of the document's own hue: no art to fetch, and always the same color */
  .cover {
    display: grid;
    place-items: center;
    flex: none;
    width: 6.5rem;
    height: 8.75rem;
    border-radius: 0.75rem;
    background: oklch(0.52 0.1 var(--hue));
    color: oklch(0.96 0.02 var(--hue));
    font-family: var(--reading);
    font-weight: 700;
    font-size: 2.5rem;
  }

  .cover.small {
    width: 3.25rem;
    height: 4.5rem;
    border-radius: 0.5rem;
    font-size: 1.5rem;
  }

  .continue {
    display: flex;
    gap: 1rem;
    padding: 1rem;
    border: 1px solid var(--line);
    border-radius: 1.5rem;
    background: var(--panel);
  }

  .continue .body {
    flex: 1;
    min-width: 0;
    display: grid;
    gap: 0.25rem;
    align-content: start;
  }

  .eyebrow {
    margin: 0;
    font-size: 0.75rem;
    font-weight: 600;
    letter-spacing: 0.08em;
    text-transform: uppercase;
    color: var(--text-2);
  }

  h2 {
    font-family: var(--ui);
    font-size: 1.25rem;
    font-weight: 600;
    overflow-wrap: anywhere;
  }

  .meta {
    margin: 0;
    font-size: 0.875rem;
    color: var(--text-2);
  }

  /* The line fills the space the pill does not: stacked, the two fought for the card's height, and the pill at
     the full width of the column was more weight than one word needs. It wraps on a narrow phone because the
     pill cannot shrink below its label: without the wrap it went out of the card at 360 px and off the screen
     at 320. */
  .foot {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem 0.75rem;
    margin-top: 0.375rem;
  }

  .bar {
    /* A zero basis, so line breaking does not reserve room the bar does not need, and a floor of the board's own
       24 px so the bar cannot shrink to a sliver before the row wraps: below about 355 px the line wraps and the
       bar takes the whole first row instead. */
    flex: 1 1 0;
    min-width: 1.5rem;
    height: 0.25rem;
    border-radius: 999px;
    background: var(--line);
    overflow: hidden;
  }

  .bar span {
    display: block;
    height: 100%;
    background: var(--pill);
  }

  .resume {
    flex: none;
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 0.4rem;
    min-height: var(--target);
    padding: 0 1.25rem;
    border-radius: 999px;
    background: var(--pill);
    color: var(--pill-ink);
    font-weight: 600;
    text-decoration: none;
  }

  .resume svg {
    width: 1rem;
    height: 1rem;
    fill: var(--pill-ink);
    stroke: none;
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
    display: flex;
    align-items: center;
    gap: 1rem;
    min-height: 5.5rem;
    padding: 0.75rem 0;
    color: var(--text);
    text-decoration: none;
  }

  .text {
    flex: 1;
    min-width: 0;
    display: grid;
    gap: 0.125rem;
  }

  .name {
    font-weight: 600;
    overflow-wrap: anywhere;
  }
</style>
