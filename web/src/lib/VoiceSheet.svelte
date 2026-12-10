<script lang="ts">
  import { onMount } from 'svelte';
  import { api, type Catalogue } from '#lib/api.ts';
  import type { Player } from '#lib/player.svelte.ts';
  import { entryLabel, entryState, modelNote, offered, voiceInfo } from '#lib/voices.ts';

  let { player, dialog = $bindable() }: { player: Player; dialog?: HTMLDialogElement } = $props();

  const FEW = 4;

  let catalogue = $state<Catalogue | undefined>();
  let all = $state(false);
  let picked = $state('');

  onMount(async () => {
    try {
      const { models } = await api.getVoices();
      catalogue = models.find((m) => m.id === player.doc?.model) ?? models[0];
    } catch {
      // Without the catalogue the sheet still offers the voice she has, and says nothing is known of the rest.
    }
  });

  // Reopening starts from what is playing, not from a pick she abandoned.
  function opened() {
    picked = player.switchingTo ?? player.voice;
  }
  export function open() {
    opened();
    dialog?.showModal();
  }

  const voices = $derived(offered(catalogue, player.voice));
  const shown = $derived(all ? voices : voices.slice(0, FEW));
  const current = $derived(voiceInfo(player.voice));
  const choice = $derived(voiceInfo(picked || player.voice));
  const changed = $derived(picked !== '' && picked !== player.voice);

  function confirm() {
    if (changed) void player.setVoice(picked);
    dialog?.close();
  }
</script>

<dialog bind:this={dialog} aria-labelledby="voice-title">
  <div class="grip" aria-hidden="true"></div>
  <header>
    <h2 id="voice-title">Voice</h2>
    <button class="close" aria-label="Close" onclick={() => dialog?.close()}>
      <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M6 6l12 12M18 6L6 18" /></svg>
    </button>
  </header>

  <div class="list" role="radiogroup" aria-label="Voice">
    {#each shown as v (v.id)}
      <button role="radio" aria-checked={picked === v.id} onclick={() => (picked = v.id)}>
        <span class="initial" aria-hidden="true">{v.name[0]}</span>
        <span class="who">
          <span class="name">{voiceInfo(v.id).name}</span>
          <span class="detail">
            {[v.detail, v.id === catalogue?.default_voice ? 'the default' : '']
              .filter(Boolean)
              .join(' · ')}
          </span>
        </span>
        <span class="radio" aria-hidden="true"></span>
      </button>
    {/each}
  </div>

  {#if voices.length > FEW}
    <button class="more" onclick={() => (all = !all)}>
      {all ? 'Show fewer' : `Show all ${voices.length} voices`}
    </button>
  {/if}

  {#if catalogue}
    <h3>Where it is voiced, in order</h3>
    <ul class="chain">
      {#each catalogue.entries as e, i (i)}
        <li>
          <span>
            <span class="name">{entryLabel(i)}</span>
            <span class="detail">
              {i === 0 ? modelNote(catalogue) : 'Same voices · tried next'}
            </span>
          </span>
          <span class="state" data-state={entryState(e)}>{entryState(e)}</span>
        </li>
      {/each}
    </ul>
    {#if catalogue.voices_error}
      <p class="detail">
        The other voices cannot be listed right now. Heart and your current voice still work.
      </p>
    {/if}
  {/if}

  <p class="foot">
    A new voice renders new audio from here. What you have already heard stays as it was.
  </p>
  <button class="done" onclick={confirm}>
    {changed ? `Use ${choice.name}` : `Keep ${current.name}`}
  </button>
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

  h3 {
    margin-top: 0.75rem;
    padding-top: 1rem;
    border-top: 1px solid var(--line);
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

  .list {
    display: grid;
  }

  .list button {
    display: flex;
    align-items: center;
    gap: 1rem;
    min-height: 4.5rem;
    padding: 0.5rem 0;
    border: 0;
    background: transparent;
    text-align: left;
  }

  .initial {
    display: grid;
    place-items: center;
    flex: none;
    width: 3rem;
    height: 3rem;
    border-radius: 50%;
    background: var(--raised);
    font-weight: 600;
  }

  .who {
    flex: 1;
    display: grid;
  }

  .name {
    display: block;
    font-weight: 600;
  }

  .detail {
    display: block;
    margin: 0;
    font-size: 0.875rem;
    color: var(--text-2);
  }

  .radio {
    flex: none;
    width: 1.75rem;
    height: 1.75rem;
    border: 2px solid var(--text-3);
    border-radius: 50%;
  }

  .list button[aria-checked='true'] .radio {
    border-color: var(--pill);
    background: var(--pill);
    box-shadow: inset 0 0 0 0.3rem var(--panel);
  }

  .more {
    justify-self: start;
    min-height: var(--target);
    padding: 0;
    border: 0;
    background: transparent;
    color: var(--text-2);
    font-size: 0.875rem;
  }

  .chain {
    list-style: none;
    margin: 0;
    padding: 0;
    display: grid;
    gap: 0.75rem;
  }

  .chain li {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 1rem;
  }

  .state {
    padding: 0.25rem 0.875rem;
    border-radius: 999px;
    background: var(--raised);
    font-size: 0.8125rem;
    font-weight: 600;
  }

  .state[data-state='Asleep'] {
    color: var(--text-2);
  }

  .foot {
    margin: 0.5rem 0 0;
    padding-top: 1rem;
    border-top: 1px solid var(--line);
    font-size: 0.875rem;
    color: var(--text-2);
  }

  .done {
    min-height: 3.25rem;
    border: 0;
    border-radius: 999px;
    background: var(--pill);
    color: var(--pill-ink);
    font-weight: 600;
  }
</style>
