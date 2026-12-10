<script lang="ts">
  // Latin subsets only: the app's text is English, and each subset is one woff2 the CSP can serve itself.
  import '@fontsource/atkinson-hyperlegible/latin-400.css';
  import '@fontsource/atkinson-hyperlegible/latin-700.css';
  import '@fontsource/lexend/latin-400.css';
  import '@fontsource/lexend/latin-500.css';
  import '@fontsource/lexend/latin-600.css';
  import '@fontsource/asimovian/latin-400.css';
  import '../app.css';
  import { onMount } from 'svelte';
  import { appearance } from '#lib/appearance.svelte.ts';
  import { applyLook } from '#lib/appearance.ts';

  let { children } = $props();

  onMount(() => void appearance.load());

  // The look is set on the root so every screen and the sheets above them read the same variables.
  $effect(() => applyLook(document.documentElement, appearance.effective));
</script>

{@render children()}
