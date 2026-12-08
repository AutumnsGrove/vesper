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
        // Precompressed at build time: the binary carries the .br and .gz copies, so the Go server never
        // spends CPU compressing a file that has not changed.
        precompress: true,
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
