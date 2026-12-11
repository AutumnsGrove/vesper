<script lang="ts">
  import { focus } from './focus.svelte.ts';
  import { currentChunk, isDimmed } from './focus.ts';
  import type { Player } from './player.svelte.ts';

  let { player }: { player: Player } = $props();

  let root: HTMLElement;
  let marked: HTMLElement | null = null;
  // When the listener last scrolled by hand. The pane follows the voice, but never fights a thumb.
  // Before time zero, so the first automatic follow is not mistaken for a scroll that just happened: on a
  // reload the restored word is found immediately, and a zero start would hold the pane at the top for four
  // seconds with nothing moving to trigger another follow.
  let lastUser = Number.NEGATIVE_INFINITY;
  const HOLD_MS = 4000;

  const nowChunk = $derived(currentChunk(player.words, player.current));

  // The current word is marked on the DOM directly rather than through a class on each of tens of
  // thousands of spans: one word changes per tick, so only two nodes should be touched.
  $effect(() => {
    // The paragraphs are replaced as the timeline grows, which discards the old spans and their mark.
    void player.paragraphs;
    const i = player.current;
    marked?.classList.remove('cur');
    marked = i >= 0 ? root.querySelector<HTMLElement>(`[data-w="${i}"]`) : null;
    marked?.classList.add('cur');
    if (marked) follow(marked);
  });

  /** Keeps the current line about 60% down the screen (mockups/README.md), and only when it drifts. */
  function follow(el: HTMLElement) {
    if (performance.now() - lastUser < HOLD_MS) return;
    const r = el.getBoundingClientRect();
    const h = window.innerHeight;
    if (r.top > h * 0.25 && r.bottom < h * 0.72) return;
    window.scrollBy({ top: r.top - h * 0.6, behavior: 'smooth' });
  }

  function tap(e: MouseEvent) {
    const word = (e.target as HTMLElement).closest<HTMLElement>('[data-w]');
    if (word) player.seekWord(Number(word.dataset.w));
  }

  function byHand() {
    lastUser = performance.now();
  }
</script>

<svelte:window onwheel={byHand} ontouchmove={byHand} />

<!-- Keyboard users have the previous and next sentence keys and the seek bar, so the tap that jumps to a
     word is an extra for a pointer, not the only way in. -->
<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
<article
  bind:this={root}
  class="reader"
  class:seekable={player.hasAudio}
  class:focus={focus.active}
  onclick={tap}
>
  {#each player.paragraphs as para, p (p)}
    <p>
      {#each para.sentences as s, k (k)}
        <!-- Whitespace is text here: a stray space inside a word span would be drawn. Hence one line. -->
        <!-- prettier-ignore -->
        <span class="s" class:raw={s.chunk < 0} class:read={s.chunk >= 0 && s.chunk < nowChunk} class:now={s.chunk >= 0 && s.chunk === nowChunk} class:dim={focus.active && isDimmed(s.chunk, nowChunk)}>{#each s.parts as part, n (n)}{#if part.word !== undefined}<span class="w" data-w={part.word}>{part.text}</span>{:else}{part.text}{/if}{/each}</span>
      {/each}
    </p>
  {/each}
</article>

<style>
  .reader {
    max-width: var(--measure);
    margin: 0 auto;
    padding: 0 var(--gutter);
    font-family: var(--read-face, var(--reading));
    font-size: var(--text-size);
    line-height: var(--line-height);
  }

  p {
    margin: 0 0 1.4em;
    text-wrap: pretty;
  }

  .s {
    /* The tint wraps with the line instead of boxing the whole sentence */
    -webkit-box-decoration-break: clone;
    box-decoration-break: clone;
    border-radius: 0.3em;
    /* Only focus mode changes opacity. app.css turns every transition into 0.01ms under reduced motion,
       so the change is instant there without a rule here. */
    transition: opacity 180ms ease;
  }

  /* Focus mode keeps the current sentence and steps everything else back. Opacity on the span, so the
     line breaks, the 60%-down position and the pill do not move. */
  .dim {
    opacity: 0.32;
  }

  .s.raw {
    color: var(--text-2);
  }

  .read {
    background: var(--read);
  }

  .now {
    background: var(--band);
  }

  .seekable .w {
    cursor: pointer;
  }

  /* The pill is the only high-contrast thing on screen. A shadow, not padding, so it never reflows. */
  .w:global(.cur) {
    background: var(--pill);
    color: var(--pill-ink);
    border-radius: 0.3em;
    box-shadow: 0 0 0 0.14em var(--pill);
  }
</style>
