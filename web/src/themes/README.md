# Themes

Color and font tokens come from `@usememos/ui` (read `web/node_modules/@usememos/ui/llms.txt`,
then its color.md). Every token is a CSS variable named `--mu-<name>`; the Tailwind utilities for them
carry an `mu-` prefix (`bg-mu-surface`, `text-mu-text-secondary`).

- **Light and Dark** are the app's themes and both use `seshat.css`: `data-theme="seshat"` for Light
  and `data-theme="seshat-dark"` for Dark. `utils/theme.ts` normalizes the saved preference; the
  legacy `default` and `default-dark` identifiers from the upstream palettes resolve to `seshat` and
  `seshat-dark`, so no saved choice opens the old Memos colors.
- **Seshat** (`seshat.css`) is the product's look: paper on a desk, ink hairlines, sharp corners and
  hard offset shadows. It must set every name in the package's `themeTokens` (29 colors), with every
  text pair at 4.5:1 or more. `tests/seshat-theme.test.ts` checks both. `--mu-radius-full` is
  deliberately left alone so radios, switches, avatars and spinners stay round. `system` resolves to
  `seshat` / `seshat-dark`.
- **Paper** (`paper.css`) is the earlier warm app theme: a `[data-theme="paper"]` rule with the same
  token and contrast rules, checked by `tests/paper-theme.test.ts`.
- `default.css` sets the text fonts (self-hosted Inter and IBM Plex Mono, with platform fallbacks) and
  adds the wordmark's serif. Colors and radius are used through the package's `mu-` utilities and
  `var(--mu-*)`; the app keeps no names of its own for them. The admin "Additional style" setting must
  target the same tokens and `mu-` classes.

`.seshat-micro` in `index.css` is the 10px tracked uppercase mono label used for section headings and
card facts; it drops tracking and capitalization under Arabic, Hebrew and CJK. There is no `.dark` or
`.light` class; `color-scheme` comes from the theme rule, and the memo editor follows it.
