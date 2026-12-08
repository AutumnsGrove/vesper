#!/usr/bin/env node
// Fails if the built frontend loads anything from another origin.
//
// AGENTS.md: "No third-party font, icon or script at runtime. Bundled or absent." The CSP in
// web/vite.config.ts is the enforcement at runtime; this is the enforcement at build time, so a
// dependency that quietly adds a font CDN fails the pull request instead of the reading pane.
//
// Only constructs that cause a load are checked. A URL inside an error message or a comment is a string,
// not a request, and flagging it would teach everyone to ignore this check.

import { readdir, readFile } from 'node:fs/promises';
import { join } from 'node:path';
import { pathToFileURL } from 'node:url';

// The patterns are exported so scripts/check-no-external.test.mjs can prove each one still matches,
// and prove an ordinary URL in a string does not.
export const patterns = [
  // <script src>, <link href>, <img src>, <source src>, <audio src>, <iframe src>
  { name: 'an element attribute', re: /(?:\bsrc|\bhref)\s*=\s*["'](?:https?:)?\/\/[^\s"']+/gi },
  // CSS url(...) and @import, which is how a font or an icon sheet arrives
  { name: 'a CSS url()', re: /url\(\s*["']?(?:https?:)?\/\/[^\s"')]+/gi },
  { name: 'a CSS @import', re: /@import\s+(?:url\(\s*)?["']?(?:https?:)?\/\/[^\s"')]+/gi },
  // A module or asset pulled from another origin, or asked for at runtime
  { name: 'a network import', re: /\bimport\s*\(?\s*["']https?:\/\/[^\s"']+/gi },
  { name: 'a fetch', re: /\bfetch\s*\(\s*["']https?:\/\/[^\s"'`]+/gi },
];

const exts = new Set(['.html', '.js', '.mjs', '.css', '.json', '.svg']);

async function* walk(dir) {
  for (const entry of await readdir(dir, { withFileTypes: true })) {
    const path = join(dir, entry.name);
    if (entry.isDirectory()) yield* walk(path);
    else if (exts.has(entry.name.slice(entry.name.lastIndexOf('.')))) yield path;
  }
}

function lineOf(text, index) {
  let line = 1;
  for (let i = 0; i < index; i++) if (text.charCodeAt(i) === 10) line++;
  return line;
}

// scan returns every outside address in a built tree. The caller decides what to do about it.
export async function scan(build) {
  const hits = [];
  for await (const file of walk(build)) {
    const text = await readFile(file, 'utf8');
    for (const { name, re } of patterns) {
      re.lastIndex = 0;
      for (const match of text.matchAll(re)) {
        hits.push({ file, line: lineOf(text, match.index ?? 0), name, text: match[0].trim() });
      }
    }
  }
  return hits;
}

async function main() {
  const build = process.argv[2] ?? 'web/build';
  const hits = await scan(build);

  for (const hit of hits) console.error(`${hit.file}:${hit.line}: ${hit.name} loads ${hit.text}`);

  if (hits.length > 0) {
    console.error(`\n${hits.length} outside address(es) in ${build}. Bundle the file instead.`);
    process.exit(1);
  }
  console.log(`${build}: no outside addresses`);
}

// Only run when executed, so the test can import scan without walking a directory nobody asked for.
if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  await main();
}
