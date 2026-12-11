// The client for /api/v1 (docs/API.md). Types follow the contract; nothing here is clever. Errors come back as
// {"error": "..."} that already say what happened and what to do, so they are passed to the UI as they are.

import type { Look } from './appearance.ts';
import type { Word } from './timeline.ts';

export interface Progress {
  chunk: number;
  /** The chapter that sentence is in, so a document opens in the right one. */
  chapter: number;
  word: number;
  updated_at: string;
}

export interface Chapter {
  idx: number;
  title: string;
  level: number;
  start: number;
  end: number;
}

/** One row of GET /documents: no text, but enough to say how far along a document is (docs/API.md). */
export interface DocumentSummary {
  id: string;
  title: string;
  source: string;
  word_count: number;
  chapters: number;
  chunks: number;
  /** Chunks that need nothing more in the default voice: recorded, or with nothing to say. */
  narrated: number;
  /** Recorded length so far, null before anything is recorded. */
  duration_ms: number | null;
  progress: Progress | null;
  created_at: string;
}

export interface Doc {
  id: string;
  title: string;
  source: string;
  word_count: number;
  chunks: number;
  /** The voice it is read in: that of its latest narration, else the default (D30). */
  model: string;
  voice: string;
  created_at: string;
  chapters: Chapter[];
  progress: Progress | null;
  text: string;
}

export interface Job {
  id: string;
  document: string;
  state: 'queued' | 'running' | 'done' | 'failed';
  model: string;
  voice: string;
  chapter: number | null;
  attempts: number;
  done: number;
  total: number;
  last_error: string;
  created_at: string;
  finished_at: string | null;
  retry_at: string | null;
}

export interface Timeline {
  chapter: Chapter;
  model: string;
  voice: string;
  chunks: number;
  narrated: number;
  ready: boolean;
  duration_ms: number;
  audio: string | null;
  audio_bytes: number;
  words: Word[];
}

/** A document's look: what it shows, and whether that is its own or the library's. */
export interface DocLook {
  appearance: Look;
  own: boolean;
}

/** One model of GET /voices, with its chain in order. Entry names are machines and are never shown. */
export interface Catalogue {
  id: string;
  timings: 'word' | 'char' | 'none';
  cost_per_audio_hour_usd: number;
  default_voice: string;
  voices: string[];
  voices_error?: string;
  entries: { name: string; failures: number; open_until: string | null; last_error: string }[];
}

/** How far each chapter is recorded in the document's voice (GET /documents/{id}/narration). */
export interface ChapterNarration {
  idx: number;
  chunks: number;
  narrated: number;
  duration_ms: number;
}

export class ApiError extends Error {
  status: number;
  constructor(status: number, message: string) {
    super(message);
    this.status = status;
  }
}

/** The words to show for a failure: the service's own, which already say what to do. */
export function messageOf(e: unknown): string {
  return e instanceof Error ? e.message : 'Something went wrong. Try again.';
}

/** An upload: the body is the file itself. Errors are read the same way as a JSON call's. */
async function upload<T>(path: string, file: File): Promise<T> {
  let res: Response;
  try {
    // The content type is explicitly binary: a File the OS has no MIME mapping for has an empty type, and fetch
    // then sends no header at all. The name in the query is what tells the box what it is.
    res = await fetch(`/api/v1${path}`, {
      method: 'POST',
      headers: { 'Content-Type': file.type || 'application/octet-stream' },
      body: file,
    });
  } catch {
    throw new ApiError(0, 'Vesper cannot be reached. Check your connection and try again.');
  }
  if (res.status === 204) return undefined as T;
  const data = await res.json().catch(() => null);
  if (!res.ok) {
    throw new ApiError(res.status, data?.error ?? `The service answered ${res.status}.`);
  }
  return data as T;
}

async function call<T>(method: string, path: string, body?: unknown): Promise<T> {
  let res: Response;
  try {
    res = await fetch(`/api/v1${path}`, {
      method,
      headers: body === undefined ? undefined : { 'Content-Type': 'application/json' },
      body: body === undefined ? undefined : JSON.stringify(body),
    });
  } catch {
    throw new ApiError(0, 'Vesper cannot be reached. Check your connection and try again.');
  }
  if (res.status === 204) return undefined as T;
  const data = await res.json().catch(() => null);
  if (!res.ok) {
    throw new ApiError(res.status, data?.error ?? `The service answered ${res.status}.`);
  }
  return data as T;
}

export const api = {
  listDocuments: (cursor?: string, limit = 50) =>
    call<{ documents: DocumentSummary[]; next_cursor: string | null }>(
      'GET',
      `/documents?limit=${limit}${cursor ? `&cursor=${encodeURIComponent(cursor)}` : ''}`,
    ),
  getDocument: (id: string) => call<Doc>('GET', `/documents/${id}`),
  addText: (text: string, title?: string) =>
    call<Doc>('POST', '/documents', { text, ...(title ? { title } : {}) }),
  // A file goes up as its own bytes, not as JSON: base64 in a request body costs a third more and the
  // upload bound is already 25 MiB. The name rides in the query so the box knows what it was given, because
  // browsers send application/octet-stream for an epub more often than the right type.
  addFile: (file: File) => upload<Doc>(`/documents?name=${encodeURIComponent(file.name)}`, file),
  // A link is one page, fetched by the box at the moment it is added: the title comes from the page, so there
  // is nothing to send but the address.
  addLink: (url: string) => call<Doc>('POST', '/documents', { url }),
  narrate: (id: string, opts: { voice?: string; model?: string; chapter?: number } = {}) =>
    call<{ job: Job; created: boolean }>('POST', `/documents/${id}/narrate`, opts),
  getJob: (id: string) => call<Job>('GET', `/jobs/${id}`),
  getTimeline: (id: string, chapter = 0, voice?: string) =>
    call<Timeline>(
      'GET',
      `/documents/${id}/timeline?chapter=${chapter}${voice ? `&voice=${encodeURIComponent(voice)}` : ''}`,
    ),
  getNarration: (id: string) =>
    call<{ model: string; voice: string; chapters: ChapterNarration[] }>(
      'GET',
      `/documents/${id}/narration`,
    ),
  getVoices: () => call<{ models: Catalogue[] }>('GET', '/voices'),
  getAppearance: () => call<{ appearance: Look }>('GET', '/appearance'),
  putAppearance: (look: Look) => call<{ appearance: Look }>('PUT', '/appearance', look),
  getDocAppearance: (id: string) => call<DocLook>('GET', `/documents/${id}/appearance`),
  putDocAppearance: (id: string, look: Look) =>
    call<DocLook>('PUT', `/documents/${id}/appearance`, look),
  clearDocAppearance: (id: string) => call<DocLook>('DELETE', `/documents/${id}/appearance`),
  saveProgress: (id: string, chunk: number, word: number) =>
    call<Progress>('PUT', `/documents/${id}/progress`, { chunk, word }),
};
