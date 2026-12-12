---
title: Interface Localization
status: implemented
author: Antoine Bouteiller
date: 2026-12-11
module:
  - app/frontend/project.inlang
  - app/frontend/messages
  - app/frontend/src/lib/i18n
  - app/frontend/src/routes/+layout.ts
  - app/frontend/src/components/app-shell
  - app/frontend/src/features
  - app/backend/internal/server/session.go
  - app/backend/internal/rpcerror
  - app/backend/internal/core/users
  - app/backend/internal/services
  - app/backend/internal/core/tasks
  - app/backend/internal/core/library
  - app/backend/internal/integrations/tmdb
  - app/backend/internal/database/migrations
  - proto/armadarr/v1/session.proto
  - proto/armadarr/v1/errors.proto
  - proto/armadarr/v1/issues.proto
  - proto/armadarr/v1/library.proto
related:
  - docs/authentication.spec.md
  - docs/database_schema.spec.md
  - docs/library/catalog.spec.md
  - docs/library/metadata.spec.md
  - docs/requests.spec.md
  - docs/styling.spec.md
  - docs/tasks.spec.md
---

## Why

Armadarr's interface is English only, while the people who request titles on the public surface
are mostly French speakers. Every label, error and issue is an English sentence, and dates and
language names are formatted for English. Title names already follow the library's language rule
(`docs/library/catalog.spec.md` `[CT-10]`), but a summary is stored only in that title's metadata
language.

- `[G-1]` Show the interface in English or French, chosen by each person and kept across devices
  and surfaces.
- `[G-2]` Show a title's summary in the person's language, while its name keeps following the
  title languages rule.
- `[G-3]` Word errors and issues reported by the server in the person's language.
- `[G-4]` Format dates, numbers and language names for the person's language.
- `[NG-1]` Locales other than English and French, and right-to-left layouts.
- `[NG-2]` Localized URLs. Routes stay the same in every language.
- `[NG-3]` Translated title names and episode names. They keep following
  `docs/library/catalog.spec.md` `[CT-10]`. Episode summaries are not shown, so they are not
  translated.
- `[NG-4]` Server-side text: logs, notifications, and file and folder names stay English.

## Design

- `[PI-1]` The server returns codes, parameters and data. The client writes every sentence a person
  reads.
- `[PI-2]` The server never decides which language to answer in. A request that needs provider
  text in a language names that language.

| Decision                     | Choice                                                                                                                                                                                                                                                                                                                                                                           | Rationale                                                                                                                                      |
| ---------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------- |
| `[KD-1]` Locales             | The interface locales are `en`, the base, and `fr`, the closed set `interface_locale`. Adding one takes an enum value, a message file and its TMDB code in `[CT-3]`.                                                                                                                                                                                                             | Two locales cover the household. A closed set lets the database reject a typo.                                                                 |
| `[KD-2]` Choice              | `users.locale` stores a person's choice, `NULL` to follow the browser (`[CT-1]`). The picker writes it through `UpdateLocale`. On the private surface, a login that is an email uses that email's row, created as `docs/requests.spec.md` `[KD-6]` creates it. A private login that is not an email has no row, so its locale follows the browser and the picker is not offered. | One person who signs in on both surfaces with the same email sees one language. A login such as `name@github` has no row anywhere else either. |
| `[KD-3]` Message library     | Paraglide JS compiles `app/frontend/messages/en.json` and `fr.json` into typed functions. Plurals use its variants, which follow `Intl.PluralRules`. The locale never appears in the URL.                                                                                                                                                                                        | SvelteKit's official option. A missing parameter fails the type check, and each page ships only the messages it uses.                          |
| `[KD-4]` Names and summaries | A title's name, alternate titles and episode names keep following the title languages rule. Its summary follows the person's locale: the catalog stores one overview per interface locale beside the existing `overview` (`[CT-3]`), and the client falls back to `overview` when the locale's is empty.                                                                         | Names must match release names and folder names, which the rule governs. A summary is read, not matched.                                       |
| `[KD-5]` Provider-read pages | The title page's TMDB details request (`docs/requests.spec.md` `[CT-3]`) uses the person's locale, so the summary, tagline, genres and certification follow it. The name still follows the title languages rule. Discover rows and search show names only and keep the foreign metadata language.                                                                                | One request per page view serves both the person's language and the rule.                                                                      |
| `[KD-6]` Server text         | Connect errors carry an `ErrorDetail` with a reason code and parameters. Issues carry parameters beside their reason, without server text. The client translates both, showing a generic sentence for an unknown code and appending the server message for errors only (`[CT-4]`). Release rejection reasons are already codes.                                                  | The server stays free of wording, and an older client still shows something readable.                                                          |
| `[KD-7]` Formatting          | Every `Intl` formatter takes the current locale. No formatter is created with a fixed or browser-default locale.                                                                                                                                                                                                                                                                 | `Intl` already knows French dates, numbers and language names.                                                                                 |

## Outcome

- `[SO-1]` Each person sees the interface in English or French. A choice made on one device or
  surface applies on every other. — demonstrated by `[VC-1]`, `[VC-2]`
- `[SO-2]` A title's summary follows the person's language, and its name follows the title
  languages rule. — demonstrated by `[VC-3]`, `[VC-4]`
- `[SO-3]` Errors and issues reported by the server read in the person's language. — demonstrated
  by `[VC-5]`
- `[SO-4]` Dates, numbers and language names follow the person's language. — demonstrated by
  `[VC-6]`

## Contracts

### [CT-1] Locale choice

Kind: api · Anchor: `app/backend/internal/server/session.go#UpdateLocale`, `app/frontend/src/lib/i18n/locale.ts`

```proto
// proto/armadarr/v1/session.proto
service SessionService {
  rpc GetSession(GetSessionRequest) returns (GetSessionResponse) {
    option idempotency_level = NO_SIDE_EFFECTS;
  }
  rpc UpdateLocale(UpdateLocaleRequest) returns (UpdateLocaleResponse);
}

message GetSessionResponse {
  Surface surface = 1;
  string login = 2;
  string locale = 3;        // "en" or "fr"; empty to follow the browser
  bool locale_editable = 4; // false for a private login that is not an email
}

message UpdateLocaleRequest {
  string locale = 1; // "en", "fr", or empty to follow the browser
}
message UpdateLocaleResponse {}
```

| RPC            | Errors                                                                                                                                                        |
| -------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `UpdateLocale` | `InvalidArgument` with reason `unsupported_locale` for any other value. `FailedPrecondition` with reason `locale_not_stored` when `locale_editable` is false. |

`SessionService` is already on the public listener (`docs/authentication.spec.md` `[CT-1]`).
`GetSession` creates no row. `UpdateLocale` creates the caller's row when it is missing, as a
first public sign-in would.

```text
locale = GetSession.locale                          when not empty
       → first of navigator.languages whose primary subtag is en or fr
       → en
```

The root layout resolves the locale before the first page renders and sets `<html lang>`. The
picker offers Automatic, English and Français, each language named in itself. It sits beside the
theme switch, in the sidebar and in the More dialog (`docs/styling.spec.md` `[CT-4]`, `[CT-5.1]`). A choice
calls `UpdateLocale`, then switches the locale without a reload. A failure keeps the current
locale and shows the error.

### [CT-2] Schema

Kind: schema · Anchor: `app/backend/internal/database/migrations/00019_users.sql`, `app/backend/internal/database/migrations/00021_localization.sql`

```sql
CREATE TYPE interface_locale AS ENUM ('en', 'fr');

ALTER TABLE users ADD COLUMN locale interface_locale;  -- NULL follows the browser

CREATE TABLE movie_overviews (
  movie_id integer          NOT NULL REFERENCES movies ON DELETE CASCADE,
  locale   interface_locale NOT NULL,
  overview text             NOT NULL,  -- '' when TMDB has none in this locale
  PRIMARY KEY (movie_id, locale)
);

CREATE TABLE series_overviews (
  series_id integer          NOT NULL REFERENCES series ON DELETE CASCADE,
  locale    interface_locale NOT NULL,
  overview  text             NOT NULL,
  PRIMARY KEY (series_id, locale)
);

DELETE FROM issues;
ALTER TABLE issues DROP COLUMN message;
ALTER TABLE issues ADD COLUMN params jsonb NOT NULL DEFAULT '{}';  -- string values only
```

`docs/database_schema.spec.md` `[CT-5]`, `[CT-10]` and `[CT-12.1]` hold these columns and tables.
The migration clears existing issues and their dismissals. Sources report current issues again
with params on their next run.

### [CT-3] Overviews

Kind: invariant · Anchor: `app/backend/internal/core/library/metadata.go`, `app/backend/internal/integrations/tmdb/client.go`

| Locale | TMDB `language` | Region |
| ------ | --------------- | ------ |
| `en`   | `en-US`         | `US`   |
| `fr`   | `fr-FR`         | `FR`   |

Add, `MatchFolder`, scan and refresh already request TMDB details with `translations` appended
(`docs/library/metadata.spec.md` `[CT-1]`). From that one response they write a row for every
interface locale:

```text
overview(L) = the response's overview    when the request's language is L's TMDB language
            → translations entry with iso_639_1 = L and iso_3166_1 = L's region, data.overview
            → first translations entry with iso_639_1 = L and a non-empty data.overview
            → ''
```

`tmdb.Translation` gains `iso_3166_1` and `data.overview`. `library.Title` gains
`Overviews map[string]string`, keyed by locale. The refresh policy refreshes a title that lacks a
row for any interface locale (`docs/library/metadata.spec.md` `[CT-3.1]`).

```proto
// proto/armadarr/v1/library.proto
message Movie {
  // …existing fields
  map<string, string> overviews = N; // by interface locale; empty values omitted
}
// Series gains the same field.
```

The client shows `overviews[locale]`, or `overview` when that is missing.

### [CT-4] Server text

Kind: api · Anchor: `app/backend/internal/rpcerror/rpcerror.go`, `app/frontend/src/lib/i18n/error-message.ts`, `app/frontend/src/features/issues/issue-message.ts`

```proto
// proto/armadarr/v1/errors.proto
// Attached to a Connect error so the client can word it.
message ErrorDetail {
  string reason = 1;              // snake_case, such as "indexer_name_taken"
  map<string, string> params = 2; // raw values: names, paths, decimal numbers, provider error text
}

// proto/armadarr/v1/issues.proto
message Issue {
  reserved 5;
  reserved "message";
  // …other fields
  map<string, string> params = 9;
}
```

```text
error             → error_<reason> with all its inputs → translate with params
                  → otherwise                          → error_generic, then the server's message
issue             → issue_<source>_<reason> exists     → translate with subject and params
                    (dots in source as _)
                  → otherwise                          → issue_unknown
release rejection → release_reason_<code>              → translate, as reason-label.ts maps codes today
```

- Every error a handler returns on purpose carries an `ErrorDetail`. `Internal`, `Unknown`,
  `Canceled` and `DeadlineExceeded` errors need not.
- A reason always sends the same params; situations that need different wording use different reasons.
- A parameter is data, never an English sentence. Text from a provider, a download client or the
  operating system is passed unchanged in the parameter `error` and shown untranslated.
- Reconcile replaces a kept issue's params (`docs/tasks.spec.md` `[KD-8]`). The task failure in
  `ListTasksResponse` is an `Issue` and carries them too.
- Connect errors keep their English server message. Issues have no server message.

### [CT-5] Client messages

Kind: config · Anchor: `app/frontend/project.inlang/settings.json`

```text
app/frontend/project.inlang/settings.json   baseLocale en, locales [en, fr]
app/frontend/messages/en.json               every key
app/frontend/messages/fr.json               the same keys and inputs
app/frontend/src/lib/paraglide/             generated, not committed
app/frontend/src/lib/i18n/format.ts         date, number, plural and language-name helpers
```

- Keys are snake_case and grouped by feature prefix, such as `downloads_pause` or
  `title_request_more`.
- A count is a message input with a plural selector, never string concatenation. French `one`
  covers 0 and 1.
- Language names come from `Intl.DisplayNames([locale])`. `languageName` in
  `app/frontend/src/features/library/media-format.ts` and the names in
  `app/frontend/src/features/library-settings/languages.svelte` read the current locale.
- Stories and component tests run in `en` unless a story sets another locale.

## Acceptance

- `[VC-1]` On the public surface, Ana's row has `locale` `NULL` and her browser lists `fr-CA`,
  then `en`. The interface is French and `<html lang>` is `fr`. She picks English: `UpdateLocale`
  stores `en` and the page turns English without a reload. A second browser listing only `fr`
  signed in as Ana shows English after a reload. She picks Automatic: the row holds `NULL` and the
  first browser shows French. On the private surface, the login `ana@example.com` shares her row
  and shows her choice. The login `admin@github` gets `locale_editable` false, no picker, and
  `FailedPrecondition` with reason `locale_not_stored` from `UpdateLocale`. — demonstrates
  `[SO-1]`
- `[VC-2]` A unit test reads `en.json` and `fr.json` and fails when a key or a declared input is in
  one file only. A plural message renders "0 épisode" and "2 épisodes" in `fr`, "0 episodes" and
  "1 episode" in `en`. — demonstrates `[SO-1]`
- `[VC-3]` Set `library.languages` to native `fr` and foreign `en`. Stub TMDB movie M with
  `original_language` `en`, title `Dune` and overview `EN` in `en-US`, and `fr` translations for
  `CA` with overview `CA` and `FR` with overview `FR`. `Add` of M makes one details request and
  stores the name `Dune`, `movie_overviews` `en` → `EN` and `fr` → `FR`. `GetMovie` returns both.
  A French person sees `Dune` and `FR`, an English one `Dune` and `EN`. A movie whose stub has no
  `fr` translation stores `fr` → `''`, and a French person sees its stored `overview`. A movie
  refreshed 2 h ago with no overview rows is refreshed by the next `library.refresh` run.
  — demonstrates `[SO-2]`
- `[VC-4]` With the same setting and a person whose locale is `fr`, open `/movie/18`, outside the
  library, whose stub has `original_language` `ja`. The details request carries
  `language=fr-FR` and appends `translations`. The page shows the `en` translation's name and the
  French overview, tagline and genres. — demonstrates `[SO-2]`
- `[VC-5]` `CreateTorznabIndexer` with a taken name answers `AlreadyExists` with reason
  `indexer_name_taken` and the param `name` `Knaben`. In `fr` the toast names Knaben in French. An
  error whose reason has no message shows the French generic sentence followed by the server's
  message. The scan reports `root_folder_unreadable` for `/mnt/usb/movies` with the param
  `error` `permission denied`: in `fr` the issue reads in French, names the path, and keeps
  `permission denied` as written. An unexpectedly empty root instead reports `root_folder_empty`
  without params. An issue with an unknown reason shows a generic localized sentence. — demonstrates `[SO-3]`
- `[VC-6]` In `fr` a title page shows `1 mars 2024`, `1 234 votes` with a narrow no-break space,
  and the original language `anglais`. In `en` the same page shows `Mar 1, 2024`, `1,234 votes`
  and `English`. — demonstrates `[SO-4]`

## Caveats

- `[C-1]` `users`, with its `locale` column, is created by the requests migration.
- `[C-2]` A private login that is not an email has no stored locale (`[KD-2]`). Its locale follows
  the browser on every device.
- `[C-3]` Acceptance criteria in other specs name English labels. They run in `en`.
- `[C-4]` Paraglide JS's `setLocale` switches without a reload in the static build. The root
  layout keys the app on the locale so every message re-renders.
- `[C-5]` TMDB answers an empty overview when a language has none. `[CT-3]` relies on its
  `translations` carrying `data.overview` and `iso_3166_1` for movies and series. Tests stub TMDB,
  so this is checked against its documentation only.
