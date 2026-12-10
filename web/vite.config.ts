import { sveltekit } from '@sveltejs/kit/vite';
import adapter from '@sveltejs/adapter-static';
import { defineConfig } from 'vite';

// In production `tailscale serve` sets Tailscale-User-Login and the Go binary serves the app and the API from
// one origin. The dev server is a second origin with no such proxy, so it forwards the service's paths to a
// local `make run` and sends the header itself (docs/BUILD.md 2). Dev only: the built app never sets it.
const service = process.env.VESPER_DEV_TARGET ?? 'http://127.0.0.1:8900';
const devIdentity = process.env.VESPER_DEV_LOGIN ?? 'dev@localhost';
const forward = { target: service, headers: { 'Tailscale-User-Login': devIdentity } };

// SvelteKit 3 configures the app from here rather than from svelte.config.js.
export default defineConfig(async () => ({
  server: {
    proxy: { '/api': forward, '/audio': forward, '/healthz': forward },
  },
  // Never inline an asset as a data: URI. The CSP allows fonts from 'self' only, and a small woff2 that Vite
  // inlined would be blocked without an error anyone sees (docs/STANDARDS.md 5).
  build: { assetsInlineLimit: 0 },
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
