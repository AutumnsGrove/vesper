<script lang="ts">
  import { appearance } from '#lib/appearance.svelte.ts';
  import {
    PILL_IDS,
    SIZE,
    SPACING,
    TYPEFACES,
    pillColor,
    pillLabel,
    type Typeface,
  } from '#lib/appearance.ts';

  let { dialog = $bindable() }: { dialog?: HTMLDialogElement } = $props();

  const look = $derived(appearance.effective);
  const own = $derived(appearance.own !== null);

  function done() {
    void appearance.flush();
    dialog?.close();
  }
</script>

<dialog bind:this={dialog} aria-labelledby="look-title" onclose={() => void appearance.flush()}>
  <div class="grip" aria-hidden="true"></div>
  <header>
    <h2 id="look-title">Appearance</h2>
    <button class="close" aria-label="Close" onclick={done}>
      <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M6 6l12 12M18 6L6 18" /></svg>
    </button>
  </header>

  <!-- prettier-ignore -->
  <p class="preview">
    <span class="sentence">Call me Ishmael.</span>
    <span class="sentence now">It is a way I have of <span class="word">driving</span> off the spleen.</span>
    Whenever I find myself growing grim.
  </p>

  <h3>Highlight color</h3>
  <div class="swatches" role="radiogroup" aria-label="Highlight color">
    {#each PILL_IDS as id (id)}
      <button
        role="radio"
        aria-checked={look.pill === id}
        aria-label={pillLabel(id)}
        onclick={() => appearance.edit({ pill: id })}
      >
        <span class="dot" style="background: {pillColor(id)}">
          {#if look.pill === id}
            <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M5 12.5l4.5 4.5L19 7.5" /></svg>
          {/if}
        </span>
        <span class="swatch-name">{pillLabel(id)}</span>
      </button>
    {/each}
  </div>

  <div class="own">
    <div>
      <p class="own-title">Only for this document</p>
      <p class="hint">
        {own ? 'On, only this document.' : 'Off, it applies to everything you read.'}
      </p>
    </div>
    <button
      class="switch"
      role="switch"
      aria-checked={own}
      aria-label="Only for this document"
      onclick={() => appearance.setOwn(!own)}
    >
      <span class="state">{own ? 'On' : 'Off'}</span>
      <span class="track"><span class="thumb"></span></span>
    </button>
  </div>

  <h3>Typeface</h3>
  <div class="faces" role="radiogroup" aria-label="Typeface">
    {#each TYPEFACES as face (face.id)}
      <button
        role="radio"
        aria-checked={look.typeface === face.id}
        style="font-family: {face.stack}"
        onclick={() => appearance.edit({ typeface: face.id as Typeface })}
      >
        {face.label}
      </button>
    {/each}
  </div>

  <label class="slider">
    <span class="row"><span>Text size</span><output>{look.text_size} px</output></span>
    <input
      type="range"
      min={SIZE.min}
      max={SIZE.max}
      step={SIZE.step}
      value={look.text_size}
      oninput={(e) => appearance.edit({ text_size: e.currentTarget.valueAsNumber })}
    />
  </label>

  <label class="slider">
    <span class="row"><span>Line spacing</span><output>{look.line_height.toFixed(1)}</output></span>
    <input
      type="range"
      min={SPACING.min}
      max={SPACING.max}
      step={SPACING.step}
      value={look.line_height}
      oninput={(e) =>
        appearance.edit({ line_height: Math.round(e.currentTarget.valueAsNumber * 10) / 10 })}
    />
  </label>

  {#if appearance.error}<p class="error" role="alert">{appearance.error}</p>{/if}

  <button class="done" onclick={done}>Done</button>
</dialog>

<style>
  dialog {
    width: min(100%, 32rem);
    max-width: none;
    max-height: 94dvh;
    margin: auto auto 0;
    padding: 0.5rem var(--gutter) 1.5rem;
    border: 0;
    border-radius: 1.75rem 1.75rem 0 0;
    background: var(--bg);
    color: var(--text);
    overflow-y: auto;
  }

  dialog[open] {
    display: grid;
    gap: 0.75rem;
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
    font-family: var(--accent-face);
    font-weight: 400;
    font-size: 1.5rem;
  }

  h3 {
    margin-top: 0.5rem;
    font-family: var(--ui);
    font-size: 0.75rem;
    font-weight: 600;
    letter-spacing: 0.08em;
    text-transform: uppercase;
    color: var(--text-2);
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

  /* The sample reads the same variables as the reading pane, so what changes here is what will change there */
  .preview {
    margin: 0;
    padding: 1rem;
    border: 1px solid var(--line);
    border-radius: 1.25rem;
    background: var(--panel);
    font-family: var(--read-face, var(--reading));
    font-size: var(--text-size);
    line-height: var(--line-height);
  }

  .sentence {
    background: var(--read);
    border-radius: 0.3em;
  }

  .sentence.now {
    background: var(--band);
  }

  .word {
    background: var(--pill);
    color: var(--pill-ink);
    border-radius: 0.3em;
    padding: 0 0.15em;
  }

  .swatches {
    display: grid;
    grid-template-columns: repeat(4, 1fr);
    gap: 0.5rem;
  }

  .swatches button {
    display: grid;
    justify-items: center;
    gap: 0.25rem;
    min-height: var(--target);
    padding: 0.25rem 0;
    border: 0;
    background: transparent;
    font-size: 0.8125rem;
  }

  .dot {
    display: grid;
    place-items: center;
    width: 3rem;
    height: 3rem;
    border-radius: 50%;
  }

  .swatches button[aria-checked='true'] .dot {
    outline: 2px solid var(--pill);
    outline-offset: 3px;
  }

  .dot svg {
    width: 1.5rem;
    height: 1.5rem;
    fill: none;
    stroke: oklch(0.2 0.03 80);
    stroke-width: 2.5;
    stroke-linecap: round;
    stroke-linejoin: round;
  }

  .own {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 1rem;
    margin-top: 0.5rem;
  }

  .own p {
    margin: 0;
  }

  .own-title {
    font-weight: 600;
  }

  .hint {
    font-size: 0.8125rem;
    color: var(--text-2);
  }

  .switch {
    display: flex;
    align-items: center;
    gap: 0.75rem;
    min-height: var(--target);
    border: 0;
    background: transparent;
    font-size: 0.875rem;
    font-weight: 500;
    color: var(--text-2);
  }

  .track {
    width: 3.25rem;
    height: 2rem;
    padding: 0.25rem;
    border: 2px solid var(--line);
    border-radius: 999px;
  }

  .thumb {
    display: block;
    width: 1.25rem;
    height: 1.25rem;
    border-radius: 50%;
    background: var(--text-3);
    transition: transform 0.15s;
  }

  .switch[aria-checked='true'] .track {
    border-color: var(--pill);
    background: var(--pill);
  }

  .switch[aria-checked='true'] .thumb {
    background: var(--pill-ink);
    transform: translateX(1.25rem);
  }

  .faces {
    display: grid;
    grid-template-columns: repeat(3, 1fr);
    gap: 0.5rem;
  }

  .faces button {
    min-height: 3rem;
    border: 1px solid var(--line);
    border-radius: 999px;
    background: transparent;
    font-weight: 600;
  }

  .faces button[aria-checked='true'] {
    border-color: transparent;
    background: var(--text);
    color: var(--bg);
  }

  .slider {
    display: grid;
    gap: 0.25rem;
    margin-top: 0.5rem;
  }

  .row {
    display: flex;
    justify-content: space-between;
    font-size: 0.875rem;
    font-weight: 600;
  }

  output {
    font-weight: 400;
    color: var(--text-2);
  }

  input[type='range'] {
    width: 100%;
    min-height: var(--target);
    accent-color: var(--pill);
  }

  .error {
    margin: 0;
    color: var(--danger);
    font-size: 0.9375rem;
  }

  .done {
    min-height: 3.25rem;
    margin-top: 0.5rem;
    border: 0;
    border-radius: 999px;
    background: var(--pill);
    color: var(--pill-ink);
    font-weight: 600;
  }
</style>
