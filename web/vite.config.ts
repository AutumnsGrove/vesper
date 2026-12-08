import { sveltekit } from '@sveltejs/kit/vite';
import adapter from '@sveltejs/adapter-static';
import { defineConfig } from 'vite';

// SvelteKit 3 configures the app from here rather than from svelte.config.js.
export default defineConfig(async () => ({
  plugins: [
    await sveltekit({
      // A static fallback document, because the app routes on the client (src/routes/+layout.ts) and the
      // Go server hands every unknown path the same document (internal/serve).
      adapter: adapter({
        pages: 'build',
        assets: 'build',
        fallback: 'index.html',
        // No precompressed twins. adapter-static would write .br and .gz copies beside every asset, but
        // net/http does not negotiate them, and Go's standard library has gzip but not brotli, so the
        // .br copies would be bytes embedded in the binary and never read. Serve compressed when the
        // server can do it without a dependency (docs/BUILD.md 7).
        precompress: false,
      }),
      csp: {
        // Hash mode: SvelteKit adds a hash for every inline script it emits, so the app runs no inline
        // script and loads nothing from a third-party origin. No font CDN, no icon CDN, no analytics.
        mode: 'hash',
        directives: {
          'default-src': ['self'],
          'script-src': ['self'],
          'style-src': ['self', 'unsafe-inline'],
          'img-src': ['self', 'data:'],
          'font-src': ['self'],
          'connect-src': ['self', 'ws:', 'wss:'],
          'media-src': ['self'],
          'base-uri': ['self'],
          'form-action': ['self'],
          'frame-ancestors': ['none'],
          'object-src': ['none'],
        },
      },
    }),
  ],
}));
