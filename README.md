<h1 id="seshat">
  <img src="web/public/logo.svg" alt="" width="64" align="left" />
  &nbsp;Seshat
</h1>

### A self-hosted notebook for your memos, tasks and calendar.

Seshat is an open-source, self-hosted note-taking app: a personal timeline for
everyday writing, with tasks and a calendar beside it. Your data stays on your
own server, and you choose what to keep private or share.

> **Seshat is a fork of [Memos](https://github.com/usememos/memos)**, which is
> MIT licensed. The engine, API, data directory and export format stay
> compatible with Memos, so existing installs and archives keep working. See
> [Credits](#credits).

- **Everyday writing.** A single sentence can be a whole memo, or you can take
  your time with a longer entry, using Markdown to give your words structure.
- **A personal timeline.** Each memo stays with the day you wrote it. Tags
  connect related thoughts across those days.
- **Tasks and a calendar.** Track what is left to do and see the month, week or
  agenda, next to the notes they belong to. A task or an event is a memo in a
  documented `Task:` / `Event:` format, so it exports, imports and opens as a
  note anywhere, including on an upstream Memos instance.
- **One search, three places.** A sentence or a regular expression across
  memos, tasks and calendar events, from a single field.
- **Your own data.** Your record lives on your own server. Export everything as
  one ZIP whenever you want.

## Search

The search pill in the sidebar opens Quick Find. Type a query and press Enter;
the **Everything** scope opens `/search` with one section each for memos, tasks
and calendar events. **This view** keeps the old behaviour and narrows the
collection you are looking at instead.

- **Text** matches the whole query as a single phrase, ignoring case. `the
  calendar now has` finds that sentence, not every memo containing either word.
- **Regex** matches a case-insensitive regular expression, so `sprint\s+\d+`
  finds "sprint 12". A leading `(?i)` is implied.
- **Expression** is the server's filter language, for queries a pattern cannot
  write. It stays inside the collection you are looking at, since it filters on
  more than text.

Memos are matched by the server, page by page; tasks and events are matched
locally against their full lists. A memo hit opens the memo, and a task or
event hit opens its editor without leaving the results. The query and mode live
in the URL (`/search?q=…&mode=regex`), so a search can be bookmarked or shared.

## Quick start

The fork is built from source; no prebuilt Seshat image is published yet.

```bash
docker build -t seshat .
docker run -d \
  --name seshat \
  -p 5230:5230 \
  -v ~/.memos:/var/opt/memos \
  seshat
```

Open http://localhost:5230 and create the first account. Everything Seshat keeps
is in `~/.memos`, so back up that one folder.

The data directory, the `MEMOS_*` environment variables, the API paths and the
storage schema keep their original names: the product was renamed, the protocol
was not. Binaries and images in this repository are built from the same engine as
Memos, and the [Memos deployment guide](https://usememos.com/docs/deploy) applies
unchanged.

## Upgrading

Releases are tagged `YY.MM.N`, with release candidates as `YY.MM.N-rc.K` and no
`v` prefix. The Docker tag `stable` follows stable releases and `canary` follows
development builds. Coming from a release before v0.31.0, run
[v0.31.0](https://github.com/usememos/memos/releases/tag/v0.31.0) once first; see
the [upgrade requirements](store/migration/README.md).

## Around Seshat

- [Web Clipper](https://usememos.com/web-clipper) for
  [Chrome](https://chromewebstore.google.com/detail/memos-web-clipper/nebaoebnljalfegiidibihhkebeiklbl)
  and [Firefox](https://addons.mozilla.org/en-US/firefox/addon/memos-web-clipper/)
  saves pages, selections, and images to your memos as Markdown with a link to
  the source.
- [Memogram](https://github.com/usememos/telegram-integration) is a Telegram bot
  that saves your messages and images to your instance.
- The [API](https://usememos.com/docs/api/latest) and
  [MCP server](https://usememos.com/docs/integrations/mcp) connect Seshat to your
  own scripts and AI tools.

## Design

Seshat uses the Paper Terminal design language: paper on a desk, ink hairlines,
sharp corners and hard offset shadows. It ships as the **Seshat** and **Seshat
Dark** themes, with Light, Dark and Paper still selectable. The whole system is
built on the [`@usememos/ui`](web/node_modules/@usememos/ui) tokens, so the
engine and its components are unchanged.

## Credits

Seshat is a fork of [Memos](https://github.com/usememos/memos), Copyright the
Memos authors, used under the MIT License. The upstream project, its docs and
its companion tools are at [usememos.com](https://usememos.com/). Memos and the
Memos name belong to their authors; this fork does not claim them.

## Help and contributing

Questions and bugs for this fork go to
[this repository's issues](https://github.com/amrelhusseiny/seshat/issues).
Engine documentation lives in the [Memos docs](https://usememos.com/docs); code
changes start with the
[contributing guide](https://usememos.com/docs/development/contributing).
