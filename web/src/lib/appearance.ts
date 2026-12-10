// The look of the reading pane as the frontend draws it. The server owns which values are allowed
// (internal/appearance); this file owns what they look like, because the colors are oklch values in CSS.

export type Pill = 'amber' | 'coral' | 'rose' | 'violet' | 'sky' | 'teal' | 'green' | 'chalk';
export type Typeface = 'atkinson' | 'lexend' | 'serif';

export interface Look {
  pill: Pill;
  typeface: Typeface;
  text_size: number;
  line_height: number;
}

export const DEFAULT_LOOK: Look = {
  pill: 'amber',
  typeface: 'atkinson',
  text_size: 20,
  line_height: 1.7,
};

// The slider ranges, which are the server's too: a value outside them is a 400.
export const SIZE = { min: 16, max: 32, step: 1 } as const;
export const SPACING = { min: 1.3, max: 2.2, step: 0.1 } as const;

/** Hue and lightness of each pill. Chalk is nearly neutral, so it carries its own chroma. */
const PILLS: Record<Pill, { label: string; hue: number; chroma: number }> = {
  amber: { label: 'Amber', hue: 80, chroma: 0.15 },
  coral: { label: 'Coral', hue: 30, chroma: 0.15 },
  rose: { label: 'Rose', hue: 355, chroma: 0.15 },
  violet: { label: 'Violet', hue: 295, chroma: 0.13 },
  sky: { label: 'Sky', hue: 250, chroma: 0.13 },
  teal: { label: 'Teal', hue: 185, chroma: 0.11 },
  green: { label: 'Green', hue: 150, chroma: 0.14 },
  chalk: { label: 'Chalk', hue: 85, chroma: 0.03 },
};

export const PILL_IDS = Object.keys(PILLS) as Pill[];

export const TYPEFACES: readonly { id: Typeface; label: string; stack: string }[] = [
  {
    id: 'atkinson',
    label: 'Atkinson',
    stack: "'Atkinson Hyperlegible', 'Iowan Old Style', Georgia, serif",
  },
  {
    id: 'lexend',
    label: 'Lexend',
    stack: "'Lexend', -apple-system, BlinkMacSystemFont, 'Segoe UI', Arial, sans-serif",
  },
  { id: 'serif', label: 'Serif', stack: "'Iowan Old Style', 'Palatino Linotype', Georgia, serif" },
];

export function pillLabel(p: Pill): string {
  return PILLS[p].label;
}

/** The solid color of a pill, for the swatches and for --pill itself. */
export function pillColor(p: Pill): string {
  const { hue, chroma } = PILLS[p];
  return p === 'chalk' ? `oklch(0.9 ${chroma} ${hue})` : `oklch(0.82 ${chroma} ${hue})`;
}

/** The CSS custom properties a look sets on the page. --band is written out per color, never mixed from the
 *  pill: interpolating a warm color into the violet ground in oklch passes through magenta (app.css). */
export function lookVars(look: Look): Record<string, string> {
  const { hue, chroma } = PILLS[look.pill];
  const face = TYPEFACES.find((t) => t.id === look.typeface) ?? TYPEFACES[0]!;
  return {
    '--pill': pillColor(look.pill),
    '--pill-ink': `oklch(0.2 0.03 ${hue})`,
    '--band': `oklch(0.31 ${look.pill === 'chalk' ? 0.015 : Math.min(0.05, chroma / 2)} ${hue})`,
    '--read-face': face.stack,
    '--text-size': `${look.text_size}px`,
    '--line-height': String(look.line_height),
  };
}

/** Set a look on an element, the page's root in practice. */
export function applyLook(el: HTMLElement, look: Look): void {
  for (const [name, value] of Object.entries(lookVars(look))) el.style.setProperty(name, value);
}
