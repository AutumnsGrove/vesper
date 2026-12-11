<script lang="ts">
  import { onMount } from 'svelte';
  import { resolve } from '$app/paths';
  import { page } from '$app/state';
  import Reader from '#lib/Reader.svelte';
  import Transport from '#lib/Transport.svelte';
  import AppearanceSheet from '#lib/AppearanceSheet.svelte';
  import { appearance } from '#lib/appearance.svelte.ts';
  import ContentsSheet from '#lib/ContentsSheet.svelte';
  import { chapterTitle } from '#lib/chapters.ts';
  import { focus } from '#lib/focus.svelte.ts';
  import VoiceSheet from '#lib/VoiceSheet.svelte';
  import { Player, RATES } from '#lib/player.svelte.ts';

  const player = new Player();
  let sheet = $state<HTMLDialogElement>();
  let voiceSheet = $state<VoiceSheet>();
  let contents = $state<ContentsSheet>();

  onMount(() => {
    focus.load();
    void player.open(page.params.id!).then(() => {
      // "Add and listen" lands here asking for narration; a document that is already narrated just plays.
      if (page.state.listen && !player.ready) void player.narrate();
    });
    void appearance.openDoc(page.params.id!);
    return () => {
      player.destroy();
      appearance.closeDoc();
    };
  });

  /** The chapter on screen, named only when there are several: a pasted text's one chapter is just its title. */
  const chapter = $derived(
    player.doc && player.doc.chapters.length > 1 ? player.doc.chapters[player.chapter] : null,
  );

  function keys(e: KeyboardEvent) {
    const t = e.target as HTMLElement;
    if (t.closest('input, textarea, select') || e.metaKey || e.ctrlKey || e.altKey) return;
    // A button handles its own Space and Enter; taking Space here too would toggle twice.
    if (e.key === ' ' && !t.closest('button')) {
      e.preventDefault();
      player.toggle();
    } else if (e.key === 'ArrowRight') {
      player.sentence(1);
    } else if (e.key === 'ArrowLeft') {
      player.sentence(-1);
    } else if (e.key === '[' || e.key === ']') {
      const i = RATES.findIndex((r) => r === player.rate);
      const next = RATES[Math.max(0, Math.min(RATES.length - 1, i + (e.key === ']' ? 1 : -1)))]!;
      player.setRate(next);
    } else if (e.key === 'f' || e.key === 'F') {
      focus.toggle();
    } else if (e.key === 'Escape' && !document.querySelector('dialog[open]')) {
      focus.leave();
    }
  }
</script>

<svelte:head>
  <title>{player.doc?.title ?? 'Reading'} · Vesper</title>
</svelte:head>

<svelte:window onkeydown={keys} />

<header>
  <a class="back" href={resolve('/')} aria-label="Back to the library">
    <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M15 5l-7 7 7 7" /></svg>
  </a>
  <div class="heading">
    {#if !focus.active}
      <h1>{player.doc?.title ?? ''}</h1>
      {#if chapter}<p>{chapterTitle(chapter)}</p>{/if}
    {/if}
  </div>
  {#if !focus.active && player.doc && player.doc.chapters.length > 1}
    <button class="contents" aria-label="Chapters" onclick={() => contents?.open()}>
      <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M5 7h14M5 12h14M5 17h9" /></svg>
    </button>
  {/if}
  <!-- One button in both states, so activating it keeps focus here. The label names the action, so this is
       not also a toggle: with `aria-pressed` a screen reader would say "Leave focus, pressed" twice over. -->
  <button
    class="mode"
    class:on={focus.active}
    aria-label={focus.active ? 'Leave focus' : 'Focus mode'}
    onclick={() => focus.toggle()}
  >
    <svg viewBox="0 0 24 24" aria-hidden="true">
      <circle cx="12" cy="12" r="2.6" /><path d="M4 9V5h4M20 9V5h-4M4 15v4h4M20 15v4h-4" />
    </svg>
    {#if focus.active}<span>Leave focus</span>{/if}
  </button>
  {#if !focus.active}
    <button class="aa" aria-label="Appearance" onclick={() => sheet?.showModal()}>Aa</button>
  {/if}
</header>

<main>
  {#if player.loading}
    <p class="note" role="status">Opening your document.</p>
  {:else if !player.doc}
    <p class="note" role="alert">{player.error}</p>
    <p class="note"><a href={resolve('/')}>Back to the library</a></p>
  {:else}
    <Reader {player} />
  {/if}
</main>

{#if player.doc}
  {#if focus.active}
    <!-- The board fades the text into the ground above the transport (Focus.dc.html). The header's own
         gradient is the top edge, so only the bottom one is drawn here. -->
    <div class="fade bottom" aria-hidden="true"></div>
  {/if}
  <Transport {player} onvoice={() => voiceSheet?.open()} />
  <AppearanceSheet bind:dialog={sheet} />
  <VoiceSheet bind:this={voiceSheet} {player} />
  <ContentsSheet bind:this={contents} {player} />
{/if}

<style>
  header {
    position: sticky;
    top: 0;
    z-index: 1;
    display: flex;
    align-items: center;
    gap: 0.5rem;
    padding: 0.5rem var(--gutter);
    background: linear-gradient(var(--bg) 70%, transparent);
  }

  .back {
    width: var(--target);
    height: var(--target);
    display: grid;
    place-items: center;
    margin-left: -0.75rem;
  }

  .back svg {
    width: 1.5rem;
    height: 1.5rem;
    fill: none;
    stroke: var(--text);
    stroke-width: 2;
    stroke-linecap: round;
    stroke-linejoin: round;
  }

  .contents {
    width: var(--target);
    height: var(--target);
    display: grid;
    place-items: center;
    margin-right: -0.5rem;
    border: 0;
    background: transparent;
  }

  .contents svg {
    width: 1.5rem;
    height: 1.5rem;
    fill: none;
    stroke: var(--text);
    stroke-width: 2;
    stroke-linecap: round;
  }

  .heading {
    flex: 1;
    min-width: 0;
  }

  .aa {
    min-width: var(--target);
    height: var(--target);
    margin-right: -0.5rem;
    border: 0;
    background: transparent;
    font-weight: 600;
  }

  .mode {
    min-width: var(--target);
    height: var(--target);
    display: grid;
    place-items: center;
    border: 0;
    border-radius: calc(var(--target) / 2);
    background: transparent;
    color: inherit;
  }

  .mode svg {
    width: 1.5rem;
    height: 1.5rem;
    fill: none;
    stroke: currentColor;
    stroke-width: 1.8;
    stroke-linecap: round;
    stroke-linejoin: round;
  }

  /* Pressed, it becomes the board's "Leave focus" pill. Keeping the one node is what holds focus and
     lets `aria-pressed` announce the change (mockups/Focus.dc.html). */
  .mode.on {
    width: auto;
    margin-right: -0.5rem;
    padding: 0 1rem;
    display: flex;
    align-items: center;
    gap: 0.5rem;
    border: 1px solid var(--line);
    background: var(--panel);
    color: var(--text);
    font-family: var(--ui);
    font-size: 0.875rem;
    font-weight: 600;
  }

  h1 {
    font-family: var(--ui);
    font-size: 1rem;
    font-weight: 600;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .heading p {
    margin: 0;
    font-size: 0.8125rem;
    color: var(--text-2);
  }

  main {
    /* Room for the transport, so the last line can scroll clear of it */
    padding: 1.5rem 0 16rem;
  }

  .note {
    max-width: var(--measure);
    margin: 0 auto;
    padding: 0 var(--gutter);
    color: var(--text-2);
  }

  /* Fixed, so it sits over the pane and never moves the text. The transport paints above it. */
  .fade {
    position: fixed;
    left: 0;
    right: 0;
    pointer-events: none;
    z-index: 0;
  }

  /* The ground reaches the transport's top edge (it is about 165 px on a phone), and the last stretch
     above it is the fade. */
  .fade.bottom {
    bottom: 0;
    height: 15rem;
    background: linear-gradient(to top, var(--bg) 0 68%, transparent 100%);
  }
</style>
