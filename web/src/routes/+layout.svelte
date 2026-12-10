<script lang="ts">
  // Latin subsets only: the app's text is English, and each subset is one woff2 the CSP can serve itself.
  import '@fontsource/atkinson-hyperlegible/latin-400.css';
  import '@fontsource/atkinson-hyperlegible/latin-700.css';
  import '@fontsource/lexend/latin-400.css';
  import '@fontsource/lexend/latin-500.css';
  import '@fontsource/lexend/latin-600.css';
  import '@fontsource/asimovian/latin-400.css';
  import '../app.css';

  let { children } = $props();
</script>

{@render children()}
