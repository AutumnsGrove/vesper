<script lang="ts">
  import { RATES, type Player } from './player.svelte.ts';

  import { voiceInfo } from './voices.ts';

  let { player, onvoice }: { player: Player; onvoice: () => void } = $props();

  const SKIP_MS = 15_000;

  function clock(ms: number): string {
    const total = Math.max(0, Math.floor(ms / 1000));
    const h = Math.floor(total / 3600);
    const m = Math.floor((total % 3600) / 60);
    const s = String(total % 60).padStart(2, '0');
    return h > 0 ? `${h}:${String(m).padStart(2, '0')}:${s}` : `${m}:${s}`;
  }

  function nextRate() {
    const i = RATES.findIndex((r) => r === player.rate);
    player.setRate(RATES[(i + 1) % RATES.length]!);
  }

  const voiceName = $derived(voiceInfo(player.switchingTo ?? player.voice).name);
  const rateLabel = $derived(`${player.rate}×`);
  const narrating = $derived(player.job?.state === 'queued' || player.job?.state === 'running');
  const waitingForVoice = $derived(player.job?.state === 'queued' && !!player.job.retry_at);
</script>

{#snippet voiceChip()}
  <button class="chip voice" onclick={onvoice} aria-label={`Voice, ${voiceName}. Press to change.`}>
    {voiceName}{player.switchingTo ? '…' : ''}
  </button>
{/snippet}

<section class="transport" aria-label="Playback">
  {#if player.hasAudio}
    <div class="seek">
      <input
        type="range"
        aria-label="Position in the recording"
        min="0"
        max={Math.max(player.durationMs, 1)}
        step="100"
        value={Math.min(player.positionMs, player.durationMs)}
        oninput={(e) => player.seekMs(Number(e.currentTarget.value))}
      />
      <div class="times">
        <span>{clock(player.positionMs)}</span>
        <span>{clock(player.durationMs)}</span>
      </div>
    </div>

    <div class="buttons">
      <button class="chip" onclick={nextRate} aria-label={`Speed, ${rateLabel}. Press to change.`}>
        {rateLabel}
      </button>
      <button class="round" onclick={() => player.skip(-SKIP_MS)} aria-label="Back 15 seconds">
        <svg viewBox="0 0 24 24" aria-hidden="true">
          <path d="M12 5a7 7 0 1 1-6.7 9" />
          <path d="M12 1.5 7.5 5 12 8.5" />
          <text x="12" y="16" text-anchor="middle">15</text>
        </svg>
      </button>
      <button
        class="play"
        onclick={() => player.toggle()}
        aria-label={player.playing ? 'Pause' : 'Play'}
      >
        {#if player.playing}
          <svg viewBox="0 0 24 24" aria-hidden="true">
            <path d="M7 5h3.5v14H7zM13.5 5H17v14h-3.5z" />
          </svg>
        {:else}
          <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M8 5v14l11-7z" /></svg>
        {/if}
      </button>
      <button class="round" onclick={() => player.skip(SKIP_MS)} aria-label="Forward 15 seconds">
        <svg viewBox="0 0 24 24" aria-hidden="true">
          <path d="M12 5a7 7 0 1 0 6.7 9" />
          <path d="M12 1.5 16.5 5 12 8.5" />
          <text x="12" y="16" text-anchor="middle">15</text>
        </svg>
      </button>
      {@render voiceChip()}
    </div>

    {#if narrating}
      <p class="status" role="status">
        {#if player.waiting}
          Waiting for the next sentences to be read.
        {:else}
          Reading ahead, {player.narrated} of {player.chunks} sentences ready.
        {/if}
      </p>
    {/if}
  {:else if narrating}
    <p class="status lone" role="status">
      {#if waitingForVoice}
        The voice is not answering yet. Vesper will keep trying.
      {:else}
        Getting the first sentences ready.
      {/if}
    </p>
  {:else}
    <button class="listen" onclick={() => player.narrate()}>Listen</button>
    <div class="alone">{@render voiceChip()}</div>
  {/if}

  {#if player.error}
    <p class="error" role="alert">{player.error}</p>
  {/if}
</section>

<style>
  .transport {
    position: fixed;
    inset: auto 0 0 0;
    padding: 1rem var(--gutter) calc(1rem + env(safe-area-inset-bottom));
    background: var(--panel);
    border-radius: 1.5rem 1.5rem 0 0;
    border-top: 1px solid var(--line);
    display: grid;
    gap: 0.5rem;
    max-width: 44rem;
    margin: 0 auto;
  }

  .seek {
    display: grid;
  }

  /* A 16px thumb inside a 44px hit row (mockups/README.md) */
  input[type='range'] {
    -webkit-appearance: none;
    appearance: none;
    width: 100%;
    height: var(--target);
    margin: 0;
    background: transparent;
    cursor: pointer;
  }

  input[type='range']::-webkit-slider-runnable-track {
    height: 4px;
    border-radius: 2px;
    background: var(--line);
  }

  input[type='range']::-moz-range-track {
    height: 4px;
    border-radius: 2px;
    background: var(--line);
  }

  input[type='range']::-webkit-slider-thumb {
    -webkit-appearance: none;
    width: 16px;
    height: 16px;
    margin-top: -6px;
    border-radius: 50%;
    border: 0;
    background: var(--pill);
  }

  input[type='range']::-moz-range-thumb {
    width: 16px;
    height: 16px;
    border-radius: 50%;
    border: 0;
    background: var(--pill);
  }

  .times {
    display: flex;
    justify-content: space-between;
    margin-top: -0.5rem;
    font-size: 0.8125rem;
    color: var(--text-2);
    font-variant-numeric: tabular-nums;
  }

  .buttons {
    display: grid;
    grid-template-columns: 1fr auto auto auto 1fr;
    align-items: center;
    justify-items: center;
    gap: 0.75rem;
  }

  .chip {
    justify-self: start;
    min-width: var(--target);
    min-height: var(--target);
    padding: 0 1rem;
    border: 1px solid var(--line);
    border-radius: 999px;
    background: var(--raised);
    font-weight: 500;
    font-variant-numeric: tabular-nums;
  }

  .chip.voice {
    justify-self: end;
    max-width: 7.5rem;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .alone {
    display: flex;
    justify-content: center;
  }

  .round {
    width: var(--target);
    height: var(--target);
    display: grid;
    place-items: center;
    border: 0;
    border-radius: 50%;
    background: transparent;
  }

  .round svg {
    width: 1.75rem;
    height: 1.75rem;
    fill: none;
    stroke: var(--text);
    stroke-width: 1.6;
    stroke-linecap: round;
    stroke-linejoin: round;
  }

  .round text {
    fill: var(--text);
    stroke: none;
    font-size: 7px;
    font-weight: 600;
    font-family: var(--ui);
  }

  .play {
    width: 4.25rem;
    height: 4.25rem;
    display: grid;
    place-items: center;
    border: 0;
    border-radius: 50%;
    background: var(--pill);
  }

  .play svg {
    width: 2rem;
    height: 2rem;
    fill: var(--pill-ink);
  }

  .listen {
    min-height: 3.5rem;
    border: 0;
    border-radius: 999px;
    background: var(--pill);
    color: var(--pill-ink);
    font-weight: 600;
    font-size: 1.0625rem;
  }

  .status,
  .error {
    margin: 0;
    font-size: 0.875rem;
    text-align: center;
  }

  .status {
    color: var(--text-2);
  }

  .lone {
    padding: 1rem 0;
  }

  .error {
    color: var(--danger);
  }
</style>
