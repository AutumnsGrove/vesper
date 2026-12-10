<script lang="ts">
  import { api, type ChapterNarration } from '#lib/api.ts';
  import { STATE_LABEL, chapterState, chapterTitle, hasUnnarrated } from '#lib/chapters.ts';
  import { voiceInfo } from '#lib/voices.ts';
  import type { Player } from '#lib/player.svelte.ts';

  let { player, dialog = $bindable() }: { player: Player; dialog?: HTMLDialogElement } = $props();

  let narration = $state<ChapterNarration[]>([]);
  let failed = $state(false);

  /** The recorded state is read each time the sheet opens, not kept: it changes while a job runs. */
  export async function open() {
    dialog?.showModal();
    failed = false;
    try {
      narration = (await api.getNarration(player.doc!.id)).chapters;
    } catch {
      failed = true;
    }
  }

  const chapters = $derived(player.doc?.chapters ?? []);
  const voiceName = $derived(voiceInfo(player.voice).name);

  function go(idx: number) {
    dialog?.close();
    void player.openChapter(idx);
  }

  function rest() {
    dialog?.close();
    void player.narrateRest();
  }
</script>

<dialog bind:this={dialog} aria-labelledby="contents-title">
  <div class="grip" aria-hidden="true"></div>
  <header>
    <h2 id="contents-title">Chapters</h2>
    <button class="close" aria-label="Close" onclick={() => dialog?.close()}>
      <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M6 6l12 12M18 6L6 18" /></svg>
    </button>
  </header>

  <ol>
    {#each chapters as c (c.idx)}
      {@const state = chapterState(c.idx, player.chapter, narration[c.idx])}
      <li>
        <button
          onclick={() => go(c.idx)}
          aria-current={c.idx === player.chapter ? 'true' : undefined}
        >
          <span class="num">{c.idx + 1}</span>
          <span class="title">{chapterTitle(c)}</span>
          <span class="state" data-state={state}>{STATE_LABEL[state]}</span>
        </button>
      </li>
    {/each}
  </ol>

  {#if failed}
    <p class="note" role="alert">
      How far each chapter is recorded could not be read. The chapters still open.
    </p>
  {:else if hasUnnarrated(narration)}
    <button class="rest" onclick={rest}>Narrate the rest in {voiceName}</button>
  {/if}
</dialog>

<style>
  dialog {
    width: min(100%, 32rem);
    max-width: none;
    max-height: 90dvh;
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
    margin: 0 auto;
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

  ol {
    list-style: none;
    margin: 0;
    padding: 0;
  }

  li + li {
    border-top: 1px solid var(--line);
  }

  li button {
    display: grid;
    grid-template-columns: 1.75rem 1fr auto;
    align-items: center;
    gap: 0.75rem;
    width: 100%;
    min-height: 3.25rem;
    padding: 0.5rem 0;
    border: 0;
    background: transparent;
    text-align: left;
  }

  .num {
    color: var(--text-2);
    font-variant-numeric: tabular-nums;
  }

  .title {
    font-weight: 500;
    overflow-wrap: anywhere;
  }

  li button[aria-current='true'] .title {
    font-weight: 700;
  }

  .state {
    font-size: 0.8125rem;
    color: var(--text-2);
  }

  .state[data-state='reading'] {
    color: var(--pill);
    font-weight: 600;
  }

  .note {
    margin: 0;
    font-size: 0.875rem;
    color: var(--text-2);
  }

  .rest {
    min-height: 3.25rem;
    margin-top: 0.5rem;
    border: 1px solid var(--line);
    border-radius: 999px;
    background: transparent;
    font-weight: 600;
  }
</style>
