# Mockups

The UI spec for the player and the library. `PLAN.md` says what and why; these say what it looks like.
Phone first, and the same pane at three widths.

## What is here

Each `*.dc.html` is one board from the design canvas (a self-contained Design Component page).
They need the canvas runtime (`support.js`) to open, so `previews/` holds a still of each one.
`canvas.json` is the canvas index: board sizes and positions.

| Board | Width | Preview |
|---|---|---|
| `Main.dc.html` | phone, 390 | `previews/reading-phone.png` |
| `iPad.dc.html` | iPad, 1024 | `previews/reading-ipad.png` |
| `Laptop.dc.html` | laptop, 1440 | `previews/reading-laptop.png` |
| `Highlight.dc.html` | the highlight at three widths, and the eight pill colors | `previews/highlight.png` |
| `Focus.dc.html` | phone | `previews/focus-phone.png` |
| `Voice.dc.html` | phone, voice picker and engine chain | `previews/voice-phone.png` |
| `Appearance.dc.html` | phone, pill color, typeface, size (interactive) | `previews/appearance-phone.png` |
| `Library.dc.html` | phone | `previews/library-phone.png` |
| `LibraryLaptop.dc.html` | laptop, with a detail panel | `previews/library-laptop.png` |
| `Add.dc.html` | phone, add text, link or file | `previews/add-phone.png` |
| `Resume.dc.html` | phone, resume prompt | `previews/resume-phone.png` |

## Decisions the boards encode

- **Dark only.** There is no light theme. If one is ever wanted it is its own piece of work.
- **Type.** Atkinson Hyperlegible for reading and titles, Lexend for the interface, Asimovian as an
  occasional accent (the wordmark and a few screen titles). The mockups load them from Google Fonts;
  the app must bundle them, per `AGENTS.md`.
- **The highlight.** Already read is a soft tint, the current sentence is a band, the current word is
  a solid pill and the only high-contrast thing on screen. The pill uses a box shadow, not padding,
  so it never reflows.
- **Pill color is a setting.** Eight options (Amber, Coral, Rose, Violet, Sky, Teal, Green, Chalk),
  the same dark text on each, chosen once or per document. The default is Amber.
- **Voice.** Heart is the default (D16). The picker shows the engine chain in order with its state
  and cost, and says that a new voice renders new audio rather than replacing the old.
- **Layout.** The current line sits about 60% down. Phone has the transport in the thumb zone, iPad
  a floating transport, laptop a contents rail, the pane, and transport and voice on the right.
- **Placeholders.** The sample book is Moby-Dick (public domain). Titles, durations and percentages
  in the library are made up. The typeface choices on the Appearance board are not final.

## Not drawn yet

Settings and the update handshake (D20), bookmarks, and the cold-fetch spinner for a chapter that has
to come back from the vault.
