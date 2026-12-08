---
title: Design System and Styling
status: amended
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
- `[G-4]` The shell and every control work on a 390 px wide phone, with no sideways scrolling and
  navigation within thumb reach.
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

| Decision                    | Choice                                                                                                                                                                                                                                        | Rationale                                                                                                                                        |
| --------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------ |
| `[KD-1]` Token source       | `app/frontend/src/styles/theme/tokens.css` keeps the mockup's names (`--surface-1`, `--t-title1`, `--s-4`, `--r-btn`, …). `docs/mockups/index.html` links that file.                                                                          | One file means the mockup cannot drift from the client.                                                                                          |
| `[KD-2]` Global CSS         | `app/frontend/src/styles/global.css` imports the tokens, declares the Geist and Geist Mono faces, and holds the layered reset and base rules, including the focus ring and reduced motion. The root layout and Storybook's preview import it. | Everything else is scoped to its owner.                                                                                                          |
| `[KD-3]` Theme              | `data-theme="light"` or `"dark"` on `<html>` forces a theme. Without it, `prefers-color-scheme` decides (`[CT-2]`).                                                                                                                           | Matches the mockup's three-way switch, and a document-level attribute reaches dialogs in the top layer.                                          |
| `[KD-4]` Component layout   | `app/frontend/src/components/ui/<category>/<component>/<component>.svelte` beside `<component>.stories.svelte`, imported by path with no barrel (`[CT-1]`).                                                                                   | Categories group the Storybook sidebar. A path import keeps unused components out of a bundle.                                                   |
| `[KD-5]` App presentation   | The app shell, navigation and placeholder screens live in `app/frontend/src/components/` outside `ui/`. `ui/` imports no app, route or feature code.                                                                                          | Reusable controls stay free of app policy.                                                                                                       |
| `[KD-6]` Icons              | Hugeicons 4.4.0 (MIT), the mockup's sprite set, as one Svelte component per icon under `ui/data-display/icons/` (`[CT-3]`).                                                                                                                   | Per-icon components tree-shake and carry an accessible name when one is given.                                                                   |
| `[KD-7]` Fonts              | Geist and Geist Mono variable fonts from the `geist` package 1.9.2 (OFL), vendored in `app/frontend/src/styles/fonts/`.                                                                                                                       | The binary serves them; the mockup's Google Fonts request would break offline and on a Tailscale-only host.                                      |
| `[KD-9]` Breakpoints        | Media queries at 1100, 860 and 640 px, the mockup's. A table stacks its rows by a container query at 900 px of its own width (`[CT-4]`).                                                                                                      | CSS custom properties cannot appear in a media query, so the widths are fixed here. A container query lets a table stack beside the sidebar too. |
| `[KD-10]` Narrow navigation | At 860 px and below a bottom tab bar replaces the sidebar. It shows up to four sections and More, which opens the other sections, the theme switch and the server status in a dialog (`[CT-5.1]`). The icon rail and `--rail` are removed.    | The rail kept navigation at the screen's edge, out of thumb reach, and left a 68 px column on a phone.                                           |
| `[KD-11]` Shell insets      | The shell sets `--shell-sidebar-width`, `--shell-top-inset` and `--shell-bottom-inset` on `:root` for the space it uses. `ActionBar`, the toaster and the table's sticky header offset themselves by them, with `0px` as fallback.            | Fixed and sticky elements clear the sidebar, the top bar and the tab bar without importing the shell (`[KD-5]`), and sit flush outside it.       |
| `[KD-8]` Ahead of features  | Components exist before any production caller. knip ignores unused files and exports under `ui/` until features use them.                                                                                                                     | The design system is built from the mockup as one piece; the ignore is removed once features cover it.                                           |

## Outcome

- `[SO-1]` Each control in the mockup is a component with a story that shows its variants and
  states. — demonstrated by `[VC-1.1]`
- ~~`[SO-2]` The shell from the mockup frames every route: sidebar navigation that marks the
  current section, a search field focused by ⌘K or Ctrl+K, the theme switch and the server status.
  — demonstrated by `[VC-2]`~~
- `[SO-2.1]` The shell from the mockup frames every route: navigation that marks the current
  section, a search field focused by ⌘K or Ctrl+K, the theme switch and the server status. Wide
  screens navigate from the sidebar, and screens 860 px wide or narrower from a bottom tab bar. —
  demonstrated by `[VC-2.1]`, `[VC-4.1]`
- `[SO-3]` A chosen theme survives a reload, and "Follow the system" clears it. — demonstrated by
  `[VC-3]`
- `[SO-4]` On a 390 px wide screen, dialogs open as bottom sheets, the action bar and toasts sit
  above the tab bar, filter pills scroll on one line, and a table shows each row as a stacked
  card. — demonstrated by `[VC-5]`

## Contracts

### [CT-1] Component catalogue

Kind: boundary · Anchor: `app/frontend/src/components/ui`

| Category       | Components                                                                                     |
| -------------- | ---------------------------------------------------------------------------------------------- |
| `actions`      | `button`, `text-link`, `segmented-control`, `filter-pills`                                     |
| `data-display` | `icons`, `kbd`, `status`, `progress-bar`, `tag`, `poster-card`, `sparkline`, `table`           |
| `feedback`     | `banner`, `empty-state`, `skeleton`, `toast`                                                   |
| `forms`        | `text-field`, `select-field`, `checkbox`, `check-row`, `search-input`, `file-drop`, `combobox` |
| `layout`       | `panel`                                                                                        |
| `overlays`     | `dialog`, `action-bar`                                                                         |

Story titles are `<Category>/<Component>`, such as `Forms/Text Field`. Status colours are the
tones `info`, `idle`, `wait`, `check`, `ok` and `fail`, named after their tokens. Mapping a domain
state, such as a download's status, to a tone belongs to the feature.

`combobox` follows the Torznab category picker's selection behavior. It exposes a button and a
named group of toggle buttons, not an editable input. A checkmark marks each selected option.
The trigger shows the caller's empty label, the selected option's label, or the number of selected
options.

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

### [CT-4] Responsive layout

Kind: boundary · Anchor: null

| At or below | Owner             | Behavior                                                                                                                                                                                                                                |
| ----------- | ----------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 860 px      | shell             | The sidebar is hidden and the tab bar is fixed to the bottom, above the safe-area inset (`[CT-5.1]`). The content's bottom padding clears it.                                                                                           |
| 860 px      | topbar            | The logo, linking to the surface's start page, leads the bar. The search field takes the remaining width.                                                                                                                               |
| 860 px      | `search-input`    | The shortcut hint is hidden.                                                                                                                                                                                                            |
| 860 px      | toaster           | Toasts stack above `--shell-bottom-inset`, spanning the width less `--s-3` on each side.                                                                                                                                                |
| 860 px      | `action-bar`      | Centred above `--shell-bottom-inset`.                                                                                                                                                                                                   |
| 640 px      | `dialog`          | A bottom sheet: full width, at most 90 dvh tall, top corners rounded, rising from the bottom, padded by the safe-area inset.                                                                                                            |
| 640 px      | `action-bar`      | Spans the width less `--s-3` on each side. The label and the dismiss button share the first row, and the actions share the second row equally.                                                                                          |
| 640 px      | `filter-pills`    | One line that scrolls sideways.                                                                                                                                                                                                         |
| 900 px wide | `table` container | Stacked rows: column headers are hidden, and with selection the header shows only the select-all checkbox with a visible "Select all". Each row is a card with its checkbox at the top left, laid out by the columns' `stacked` values. |

`--tabbar: 60px` joins the layout tokens, and `--rail` leaves them.

```ts
// app/frontend/src/components/ui/data-display/table/table.svelte
export interface TableColumn {
  align?: 'end' | 'start'
  key: string
  label: string
  width?: 'fill' | 'shrink'
  /** Stacked layout: 'full' cells come first, one line each, then 'inline' cells wrap on one line. Default 'inline'. */
  stacked?: 'full' | 'hidden' | 'inline'
  /** Stacked layout: prefixes an inline cell with the column label. */
  stackedLabel?: boolean
}
```

- Both layouts keep `table`, `row` and `cell` roles and the same selection behaviour.
- An inline cell whose snippet renders nothing takes no space.
- Skeleton rows show one full-width bar per `full` column.

```ts
// app/frontend/src/components/ui/overlays/action-bar/action-bar.svelte, added props
onDismiss?: () => void // renders a ghost button that ends the bar, named by dismissLabel
dismissLabel?: string  // default 'Clear'
```

### ~~[CT-5] Tab bar~~

~~Kind: boundary · Anchor: null~~

```ts
// app/frontend/src/components/navigation/nav-items.ts
/** The tab bar shows the first four of these that the surface can see, in this order. */
export const tabHrefs: readonly NavItem['href'][] = ['/', '/movies', '/series', '/downloads', '/requests']
```

- ~~`app/frontend/src/components/app-shell/tab-bar.svelte` is a `nav` named "Main". Each tab shows
  its icon above its label and carries `aria-current="page"` under `isCurrentPath`.~~
- ~~The last tab is More, a button that opens a `Dialog` titled "More". It lists every visible nav
  item that is not a tab, then the theme switch with text labels, then the server status.
  Choosing a link closes it. More carries `aria-current="page"` when the current path belongs to
  one of its items.~~
- ~~On the public surface the tab bar shows Requests and More, and More holds only the theme switch
  and the server status.~~

### [CT-5.1] Tab bar

Kind: boundary · Anchor: null

```ts
// app/frontend/src/components/navigation/nav-items.ts
/** The tab bar shows the first four of these that the surface can see, in this order. */
export const tabHrefs: readonly NavItem['href'][] = ['/', '/movies', '/series', '/downloads', '/discover', '/requests']
```

- `app/frontend/src/components/app-shell/tab-bar.svelte` is a `nav` named "Main". Each tab shows
  its icon above its label and carries `aria-current="page"` under `isCurrentPath`.
- The last tab is More, a button that opens a `Dialog` titled "More". It lists every visible nav
  item that is not a tab, then the theme switch with text labels, then the server status.
  Choosing a link closes it. More carries `aria-current="page"` when the current path belongs to
  one of its items.
- On the public surface the tab bar shows Discover, Requests and More, and More holds only the
  theme switch and the server status.

## Acceptance

- ~~`[VC-1]` Each component's story file shows its variants and states, and has a play function
  that asserts its behaviour through roles and names, run by `just test`. — demonstrates `[SO-1]`~~
- `[VC-1.1]` Each component's story file shows its variants and states in stories without a play
  function. Stories tagged `!dev` assert its behaviour through roles and names, run by `just test`
  and hidden from the Storybook sidebar. — demonstrates `[SO-1]`
- ~~`[VC-2]` `app/frontend/src/components/app-shell/app-shell.stories.svelte` renders the shell at
  `/downloads`: the Downloads link has `aria-current="page"` and Today does not, and ⌘K focuses the
  "Search" textbox. — demonstrates `[SO-2]`~~
- `[VC-2.1]` `app/frontend/src/components/app-shell/app-shell.stories.svelte` renders the shell at
  `/downloads` in a 1280 px wide viewport: the sidebar's Downloads link has `aria-current="page"`
  and Today does not, no tab bar is visible, and ⌘K focuses the "Search" textbox. — demonstrates
  `[SO-2.1]`
- `[VC-3]` In the same stories, choosing Dark sets `data-theme="dark"` on `<html>` and stores
  `dark`. Choosing "Follow the system" removes both. — demonstrates `[SO-3]`
- ~~`[VC-4]` The same stories in a 390 px wide viewport: at `/downloads` the sidebar is not visible,
  and the tab bar shows Today, Movies, Series, Downloads and More in that order, with Downloads
  current. More opens the "More" dialog listing Calendar, Requests, Subtitles, Indexers, Activity
  and Settings, the theme switch and the server status. Choosing Dark there sets
  `data-theme="dark"`, and choosing Settings closes the dialog. `tabBarItems` in
  `app/frontend/src/components/navigation/surface-routes.ts` puts Settings, and so
  `/settings/download-clients`, under More, and gives the public surface the single tab Requests
  and an empty More. — demonstrates `[SO-2.1]`~~
- `[VC-4.1]` The same stories in a 390 px wide viewport: at `/downloads` the sidebar is not visible,
  and the tab bar shows Today, Movies, Series, Downloads and More in that order, with Downloads
  current. More opens the "More" dialog listing Discover, Requests, Subtitles, Indexers, Activity
  and Settings, the theme switch and the server status. Choosing Dark there sets
  `data-theme="dark"`, and choosing Settings closes the dialog. `tabBarItems` in
  `app/frontend/src/components/navigation/surface-routes.ts` puts Settings, and so
  `/settings/download-clients`, under More, and gives the public surface the tabs Discover and
  Requests and an empty More. — demonstrates `[SO-2.1]`
- `[VC-5]` In a 390 px wide viewport, the component stories assert: the open dialog's box spans
  the viewport width and its bottom edge meets the viewport's. A visible `ActionBar` with
  `onDismiss` lies inside the viewport above `--shell-bottom-inset`, and its Clear button calls the
  handler. The document never scrolls sideways under `FilterPills` with eight pills. A `Table` with
  a `hidden` column and a `stackedLabel` column hides that column's cells, shows the label prefix,
  shows "Select all" as visible text, and still toggles a row by its checkbox found by role. —
  demonstrates `[SO-4]`

## Caveats

- `[C-1]` Synthetic key events from Storybook's `userEvent` do not trigger the browser's own
  Escape handling, so the dialog stories test closing through the close button and the backdrop.
- `[C-2]` The topbar search field has no search behind it yet; the search feature gives it one.
- ~~`[C-3]` The mockup's navigation counts (requests, downloads, subtitles) wait for the features
  that produce them.~~
- `[C-3.1]` The mockup's navigation counts (requests, downloads, subtitles), on the sidebar, the
  tab bar and in More, and the dot on More wait for the features that produce them.
- `[C-4]` Between 641 and 860 px, the More dialog opens centred, not as a bottom sheet.
