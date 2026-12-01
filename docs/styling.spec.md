---
title: Design System and Styling
status: implemented
author: Antoine Bouteiller
date: 2026-11-30
module:
  - app/frontend/src/styles
  - app/frontend/src/components
  - app/frontend/.storybook
related:
  - docs/project_foundation.spec.md
  - docs/mockups/index.html
---

## Why

`docs/mockups/index.html` fixes how Armadarr looks and behaves before any screen is built. Each
feature that lands needs the same controls, statuses and surfaces, in both themes, without copying
CSS from the mockup or inventing a variant of its own. The client therefore owns one design system:
one token vocabulary shared with the mockup, and one component per control the mockup shows, each
with stories that are both its catalogue and its tests.

- `[G-1]` One set of design tokens, read by the mockup and the client alike.
- `[G-2]` Every control in the mockup exists once, as a component that owns its presentation.
- `[G-3]` Light, dark and system themes apply before first paint and to the whole document.
- `[NG-1]` A utility-class framework, a CSS preprocessor, or a styling runtime.
- `[NG-2]` A caller-facing styling API: `class`, `style`, CSS-variable maps or `unstyled` variants.
- `[NG-3]` Screens: the mockup's Today, Movies and Downloads pages land with their features.

## Design

- `[PI-1]` Tokens are the only shared styling: a component reads `var(--…)` from
  `app/frontend/src/styles/theme/tokens.css` and nothing from another component.
- `[PI-2]` The DOM owner styles itself: scoped `<style>` blocks, private class names. A parent owns
  only the external layout of its children: position, gaps, grid placement.
- `[PI-3]` Props express intent: content, behaviour, accessibility, and finite literal unions such
  as `tone`, `size` and `variant` that a caller or the mockup actually uses.

| Decision                   | Choice                                                                                                                                                                                                                                        | Rationale                                                                                                   |
| -------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------- |
| `[KD-1]` Token source      | `app/frontend/src/styles/theme/tokens.css` keeps the mockup's names (`--surface-1`, `--t-title1`, `--s-4`, `--r-btn`, …). `docs/mockups/index.html` links that file.                                                                          | One file means the mockup cannot drift from the client.                                                     |
| `[KD-2]` Global CSS        | `app/frontend/src/styles/global.css` imports the tokens, declares the Geist and Geist Mono faces, and holds the layered reset and base rules, including the focus ring and reduced motion. The root layout and Storybook's preview import it. | Everything else is scoped to its owner.                                                                     |
| `[KD-3]` Theme             | `data-theme="light"` or `"dark"` on `<html>` forces a theme. Without it, `prefers-color-scheme` decides (`[CT-2]`).                                                                                                                           | Matches the mockup's three-way switch, and a document-level attribute reaches dialogs in the top layer.     |
| `[KD-4]` Component layout  | `app/frontend/src/components/ui/<category>/<component>/<component>.svelte` beside `<component>.stories.svelte`, imported by path with no barrel (`[CT-1]`).                                                                                   | Categories group the Storybook sidebar. A path import keeps unused components out of a bundle.              |
| `[KD-5]` App presentation  | The app shell, navigation and placeholder screens live in `app/frontend/src/components/` outside `ui/`. `ui/` imports no app, route or feature code.                                                                                          | Reusable controls stay free of app policy.                                                                  |
| `[KD-6]` Icons             | Hugeicons 4.4.0 (MIT), the mockup's sprite set, as one Svelte component per icon under `ui/data-display/icons/` (`[CT-3]`).                                                                                                                   | Per-icon components tree-shake and carry an accessible name when one is given.                              |
| `[KD-7]` Fonts             | Geist and Geist Mono variable fonts from the `geist` package 1.9.2 (OFL), vendored in `app/frontend/src/styles/fonts/`.                                                                                                                       | The binary serves them; the mockup's Google Fonts request would break offline and on a Tailscale-only host. |
| `[KD-8]` Ahead of features | Components exist before any production caller. knip ignores unused files and exports under `ui/` until features use them.                                                                                                                     | The design system is built from the mockup as one piece; the ignore is removed once features cover it.      |

## Outcome

- `[SO-1]` Each control in the mockup is a component with a story that shows its variants and
  states. — demonstrated by `[VC-1]`
- `[SO-2]` The shell from the mockup frames every route: sidebar navigation that marks the current
  section, a search field focused by ⌘K or Ctrl+K, the theme switch and the server status. —
  demonstrated by `[VC-2]`
- `[SO-3]` A chosen theme survives a reload, and "Follow the system" clears it. — demonstrated by
  `[VC-3]`

## Contracts

### [CT-1] Component catalogue

Kind: boundary · Anchor: `app/frontend/src/components/ui`

| Category       | Components                                                                           |
| -------------- | ------------------------------------------------------------------------------------ |
| `actions`      | `button`, `text-link`, `segmented-control`, `filter-pills`                           |
| `data-display` | `icons`, `kbd`, `status`, `progress-bar`, `tag`, `poster-card`, `sparkline`, `table` |
| `feedback`     | `banner`, `empty-state`, `skeleton`, `toast`                                         |
| `forms`        | `text-field`, `select-field`, `checkbox`, `check-row`, `search-input`, `file-drop`   |
| `layout`       | `panel`                                                                              |
| `overlays`     | `dialog`, `action-bar`                                                               |

Story titles are `<Category>/<Component>`, such as `Forms/Text Field`. Status colours are the
tones `info`, `idle`, `wait`, `check`, `ok` and `fail`, named after their tokens. Mapping a domain
state, such as a download's status, to a tone belongs to the feature.

### [CT-2] Theme

Kind: config · Anchor: `app/frontend/src/lib/client/theme.svelte.ts`, `app/frontend/src/app.html`

```ts
type ThemePreference = 'light' | 'system' | 'dark'
export const theme: { preference: ThemePreference }
export const setTheme: (preference: ThemePreference) => void
```

- `localStorage['armadarr-theme']` holds `light` or `dark`. `system` removes the key and the
  attribute.
- An inline script in `app/frontend/src/app.html` applies the stored value before first paint.

### [CT-3] Icons

Kind: api · Anchor: `app/frontend/src/components/ui/data-display/icons/icon-types.ts`

```ts
type IconProps = ({ 'aria-hidden'?: true; 'aria-label'?: never } | { 'aria-hidden'?: never; 'aria-label': string }) & {
  size?: 'xs' | 'sm' | 'md' | 'lg' | 'xl' // 13, 15, 18 (default), 28, 36 px
}
```

An icon is decorative unless it has an `aria-label`. It strokes with `currentColor`. Its owner may
set `--owner-icon-size` and `--owner-icon-stroke` on its own element to resize it.

## Acceptance

- `[VC-1]` Each component's story file shows its variants and states, and has a play function that
  asserts its behaviour through roles and names, run by `just test`. — demonstrates `[SO-1]`
- `[VC-2]` `app/frontend/src/components/app-shell/app-shell.stories.svelte` renders the shell at
  `/downloads`: the Downloads link has `aria-current="page"` and Today does not, and ⌘K focuses the
  "Search" textbox. — demonstrates `[SO-2]`
- `[VC-3]` In the same stories, choosing Dark sets `data-theme="dark"` on `<html>` and stores
  `dark`. Choosing "Follow the system" removes both. — demonstrates `[SO-3]`

## Caveats

- `[C-1]` Synthetic key events from Storybook's `userEvent` do not trigger the browser's own
  Escape handling, so the dialog stories test closing through the close button and the backdrop.
- `[C-2]` The topbar search field has no search behind it yet; the search feature gives it one.
- `[C-3]` The mockup's navigation counts (requests, downloads, subtitles) wait for the features
  that produce them.
