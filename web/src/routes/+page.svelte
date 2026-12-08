<svelte:head>
  <title>Vesper</title>
  <meta name="description" content="A book that reads to you, and shows you where it is." />
</svelte:head>

<!-- Stage 0, the skeleton. This page is replaced by the player, not extended by it. -->
<main>
  <div class="masthead">
    <h1>Vesper</h1>
    <p class="promise">A book that reads to you, and shows you where it is.</p>
  </div>

  <p class="note">
    Nothing to read in here yet. The reading pane arrives with the player, which is the next thing
    built.
  </p>
</main>

<style>
  main {
    display: grid;
    align-content: center;
    gap: 2.5rem;
    min-height: 100dvh;
    max-width: var(--measure);
    margin: 0 auto;
    padding: var(--gutter);
  }

  h1 {
    font-size: clamp(2.75rem, 9vw, 4.5rem);
    letter-spacing: -0.02em;
  }

  .promise {
    margin: 1rem 0 0;
    font-family: var(--serif);
    font-size: clamp(1.15rem, 3vw, 1.4rem);
    font-style: italic;
    color: var(--accent);
  }

  .note {
    margin: 0;
    padding-top: 1.5rem;
    border-top: 1px solid var(--line);
    max-width: 30rem;
    color: var(--text-2);
  }
</style>
