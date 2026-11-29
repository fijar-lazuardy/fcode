# fcode desktop: visual polish (T3 / shadcn look)

Desktop plan: `02-desktop-plan.md`. This step goes after Chunk 7 and **before Chunk 8**, so the RAM
numbers are measured on the final look.

## Why it looks plain

It is not GTK. MyGo draws every widget inside the window itself. GTK only provides the window frame,
menus and system dialogs, and `Theme.SetGTKCSS` never reaches MyGo-drawn UI. The plain look comes from:

1. **MyGo's default theme.** Chunks 5–7 used its stock colors, sizes, radius and the system UI font.
2. **Function-first layout.** There are no icons, spacing isn't consistent, buttons are all plain
   gray, the sidebar is a flat gray block, rows have no hover states, and the settings page is
   left-aligned.

## Target: what makes the T3 look

- A neutral zinc/gray palette with soft 1px borders, in light and dark versions.
- One corner radius used everywhere (about 8–10px).
- A clean UI font (Inter or Geist).
- Small, muted secondary text, and section labels that clearly rank below titles.
- "Ghost" buttons and sidebar rows that only show a background on hover or when selected, with one
  primary button per view.
- Icons in the sidebar and on buttons (lucide-style).
- Tight, consistent spacing on a 4px grid.

## Steps

1. **Check MyGo first.** Find out how much of `ui.Theme` can be replaced (colors, radius, fonts,
   control heights) and whether a theme can be set for the whole window. This decides how close we
   can get. Record what can't be done.
2. **Tokens.** Copy T3's color, border and radius values from its web CSS into one Go theme with
   light and dark variants. Keep it following the Settings theme switch (System/Light/Dark).
3. **Shared pieces.** Build a few helpers in `internal/app` (button variants, sidebar row, card,
   section heading, muted label) and switch every view to them: sidebar, thread, composer, approval
   cards, add project, pair, settings.
4. **Font and icons.** Ship Inter or Geist, and a small icon set holding only the icons we use.
5. **Verify.** Use the test harness snapshots (`internal/app/testdata/out`) in light and dark, plus
   one pass in the real app.

## Limits

- It won't be pixel-identical to the web app. Subtle shadows, blur and fine text rendering behave
  differently in a native renderer.
- No animations that keep redrawing. T3's own rules forbid them, and they would hurt the RAM and CPU
  targets.
- A bundled font adds a few MB to the binary. Check its effect on private memory in Chunk 8.

## Composer polish (deferred)

Composer work that is cosmetic or needs a design decision, not correctness:

- **Live markdown preview.** The composer is a plain text area, so markdown only renders after send.
  Start with a preview panel below the input; a rich text editor is the bigger alternative.
- **Image attach/paste.** Paste should attach an image, not just plain text.
- **@ file references.** Autocomplete over server-side files; needs an RPC so it does not pick local
  paths.
- **Context selector.** Model/context picker in the thread header.

## Estimate

About 1 day.
