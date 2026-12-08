// Tests for the no-outside-addresses guard. A guard nobody has seen fail is a guard nobody trusts, so
// each pattern is exercised against a fixture that really would load something, and against an ordinary
// URL in a string that would not.

import assert from 'node:assert/strict';
import { mkdtemp, mkdir, writeFile, rm } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { after, describe, it } from 'node:test';
import { scan } from './check-no-external.mjs';

const roots = [];

async function fixture(files) {
  const root = await mkdtemp(join(tmpdir(), 'vesper-guard-'));
  roots.push(root);
  for (const [name, body] of Object.entries(files)) {
    const path = join(root, name);
    await mkdir(join(path, '..'), { recursive: true });
    await writeFile(path, body);
  }
  return root;
}

after(async () => {
  await Promise.all(roots.map((root) => rm(root, { recursive: true, force: true })));
});

describe('check-no-external', () => {
  it('passes a build that only references its own files', async () => {
    const root = await fixture({
      'index.html':
        '<link rel="icon" href="/favicon.svg"><script src="/_app/start.js" type="module"></script>',
      '_app/start.js': 'console.log("vesper")',
      '_app/app.css': 'body { background: url("/bg.png") }',
    });

    assert.deepEqual(await scan(root), []);
  });

  it('catches a font stylesheet', async () => {
    const root = await fixture({
      'index.html': '<link rel="stylesheet" href="https://fonts.googleapis.com/css2?family=Inter" />',
    });

    const hits = await scan(root);
    assert.equal(hits.length, 1);
    assert.match(hits[0].text, /fonts\.googleapis\.com/);
  });

  it('catches a font file inside CSS', async () => {
    const root = await fixture({
      '_app/app.css': '@font-face { src: url(https://cdn.example/inter.woff2) format("woff2") }',
    });

    const hits = await scan(root);
    assert.equal(hits.length, 1, 'one @font-face must be one finding');
    assert.match(hits[0].text, /cdn\.example/);
  });

  it('catches a CDN import and a runtime fetch', async () => {
    const root = await fixture({
      '_app/start.js':
        'import "https://cdn.example/lib.js";\nfetch("https://api.example/words");\n',
    });

    const hits = await scan(root);
    assert.equal(hits.length, 2);
    assert.deepEqual(
      hits.map((hit) => hit.line),
      [1, 2],
    );
  });

  it('does not flag a URL that is only a string', async () => {
    const root = await fixture({
      '_app/start.js': 'console.error("see https://svelte.dev/docs for details");',
      'index.html': '<!-- vendored from https://example.com/thing in 2026 -->',
    });

    assert.deepEqual(await scan(root), []);
  });

  it('ignores the precompressed copies', async () => {
    // The .br and .gz twins hold the same bytes; scanning them would report every finding three times.
    const root = await fixture({
      'index.html': '<a href="https://example.com">x</a>',
      'index.html.br': 'binary',
      'index.html.gz': 'binary',
    });

    const hits = await scan(root);
    assert.equal(hits.length, 1);
  });
});
