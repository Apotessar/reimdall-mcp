# AGENTS.md – REImdall

Rules for AI agents and humans developing this repository. Development is AI-driven; keep this file current.

## Project

- Read-only MCP server for one REI3 instance on the same host.
- Go, single static binary, MIT. Installed to `/opt/reimdall/` with `config.json` next to the binary; CLI flags and layout mirror REI3 (`r3.go`).
- MCP revision **2026-07-28**, with 2025-11-25 kept for current clients. Use only current features: no sampling, roots, `logging/setLevel`, HTTP+SSE, dynamic client registration or `Mcp-Session-Id`.

Numbers such as U23 or O4 refer to the project's internal decision log.

## Hard limits

- REImdall only reads: through its read-only PostgreSQL roles and REI3's `/status`. It never writes to REI3, never logs in to REI3, and never scripts REI3 via websocket, API or database writes. A human operates REI3 through its UI.
- Grants follow an allow-list: new tables and columns stay closed until a version package opens them. No views, triggers, RLS or `ALTER DEFAULT PRIVILEGES` on REI3 tables.
- `instance.config` is read only by `einstellungen_zeigen`, through the internal profile `konfig` (never assignable to tokens), with constant SQL and the `configKeys` list from the version package (decision U28). Secrets (`versionpkg.SecretConfigKeys`) and caller input stay out of that query.
- Deployment is one machine, one REI3 server, one REImdall. A central REImdall for remote hosts first needs the `configKeys` filter enforced in the database.
- Real log exports contain personal data and stay out of the repo; `tools/d02_test.go` reads one only via `REIMDALL_D02=<csv>`.

## Code

- Compact and easy to follow; add an abstraction only when a second caller needs it.
- Identifiers and comments in English; tool names, parameters and output in German.
- Before every commit: `gofmt`, `go vet ./...`, `go test ./...`.
- Small commits with clear English messages.

## Tool output

- Compact indented text (`tools/render.go`, decision U23): grouped (relation → attributes), long objects with a one-line `String()`. Clients such as Qwen Code pass `structuredContent` to the model too, and JSON escapes code.
- Single exception: `format=json` (`aenderungen`, `objekt_zeigen`) returns `structuredContent` with a one-line text, for programs. Add it elsewhere only together with a program that reads it. `aenderungen format=json` stays without such a program since the watch client `reimdall -wache` was removed (decision U31): its data is kept for a future use case.
- Object IDs may be shortened to 8 hex digits (`ind_d98fa6a4`); `objekt_aufloesen` accepts both forms.
- An unknown module name is an error listing all modules (`checkModule`), never an empty answer.
- New tools go into `toolSet` in `server/server.go` with their profile, and into the server instructions.

## Every change

- `README.md`: German **and** English section.
- Documentation is impersonal: no personal address (`Sie`, `du`, `you`); describe steps and requirements instead.
- `CLIENTS.md` (German and English): when TLS, authentication, transport or protocol revisions change, and the tested client versions after every client test. Mark untested platforms as untested.
- `COMPONENTS.md`: when a dependency or embedded asset is added, upgraded or removed (name, version, license, purpose). For a Go module or a new REI3 release also run `ci/licenses.sh <rei3 source> > THIRD_PARTY_LICENSES` (`TestThirdPartyLicenses` checks the versions). Every release archive contains `LICENSE` and `THIRD_PARTY_LICENSES`, and every document the README links for users (`CLIENTS.md`); `ci/release.sh` lists them.

## Version package

`packages/rei3-<fr>.json`, format in `schema/`. The `handbook` and the UI index are generated; edit their sources, never the JSON.

**Handbook** – source `handbook/rei3-<fr>.py`, built with `python3 handbook/build.py <fr> --rei3 <REI3 source>`.
- Every statement is backed by the REI3 source of that release, cited as `dir/file.go 123` or `dir/file.js 12-34`. If unsure, leave it out. `build.py` checks that each cited file exists and the lines lie within it (U24/V17), here and in code comments (`handbook/refs.py`).
- `DOCS` maps every h1/h2 chapter of the official docs (`www/help/en_us_admin.html`, `en_us_builder.html`) to a topic or to `"-: reason"`; the build fails on unmapped or stale chapters.
- `weg_*` topics are analysis paths (U22): steps and questions, no fixed findings; also offered as MCP prompts.
- `ALIASES` maps search terms to topics; they extend the fixed value list of `handbuch_lesen`. Add terms seen in real calls (audit log). `build.py` checks them.
- German, short, written for the model. Keys used by tools (`status:`, `befund:`, `spool:`, `art:`, `klasse:`) must exist; `TestHandbookPackage` checks them.

**UI index** – `packages/ui/rei3-<fr>.json`, built with `python3 ui/build.py <fr> --rei3 <REI3 source>`. Maps every caption key (`www/langs`) to components, routes and menu paths. `ENTRIES` descriptions need a source reference. Deploy it next to the package; without it `begriff_suchen` is not offered.

## REI3 update (new feature release)

Everything REImdall knows about REI3 lives in the version package (generated, checked) or in the code places below. When code starts to depend on another REI3 detail, add it to the table.

1. Build the version package: fingerprint (version gate), column inventory and deny list (`provision check`), `configKeys`, handbook, UI index. The builds name the topics whose docs or cited lines changed.
2. Compare each code place with the new REI3 source:

| Place | Mirrors in REI3 |
|---|---|
| `tools/changes.go` `fpKinds`, `partLabel`, `colLabel` | Builder object kinds and their `app.*` tables |
| `tools/changes_version.go` `topTables`, `jsonKindDE` | keys of the module transfer file (`transfer/transfer.go`, `types/types_schema.go`) |
| `tools/refindex.go` `kindDE` | `app.*` table names shown as element kinds |
| `tools/spools.go` `spoolQueries` | spool tables `instance.*_spool`, `instance_db_sync.send_spool` |
| `tools/schedules.go` query, `intervalSeconds` | `instance.schedule`, `instance.task`, `instance_cluster.node_schedule`, interval types (`scheduler/scheduler.go`) |
| `tools/logs.go` `Classify`, `routineContext`, `reSecretKV` | log messages and contexts, secret keys in request payloads |
| `tools/drift.go` `resolveCode`, object names, `fkAction` | placeholders in function code (`schema/pgFunction`), `pk_/fk_/ind_/trg_` naming (`schema/database.go`) |
| `tools/resolve.go` `resolveOne`, `rei3Schema` | constraint and index naming; REI3's own schemas (`app`, `instance*`) |
| `tools/map.go` `menuPaths`, `uncalledFunctions` | menu tree (`schema/menuTab/menuTab.go`), what refers to a backend function |
| `tools/map.go` list queries (relationen, formulare, overview) | `app.preset`, `app.relation_policy`, `app.relation.encryption`, `app.form_state`, `app.open_form`, `app.search_bar`, `app.module_start_form` |
| `tools/map_lists.go` | `app.attribute`, field kinds (`app.field.content`, `app.field_*`), `instance.*` functions in code |
| `tools/graph_frontend.go` `reJsCall`, `reJsVar`, `pgArity` | frontend function API (`app.call_backend`, `get_variable` …), argument binding (`spooler/spooler.go`) |
| `tools/function.go` `reSpool`, `reWrite` | `instance.*` functions that queue spool work |
| `tools/doc.go` `rePdfCreate` | `instance.pdf_create_*` |
| `tools/settings.go` captions query | entity columns of `instance.caption` |
| `tools/deps.go` `Status` | `/status` response (`handler/status_show`) |

3. Source references in code comments use the same form (`dir/file.go 123`, `file.js 1, 5-9`). `build.py` (or `python3 handbook/refs.py --rei3 <src>` alone) fails on a missing file or a line beyond its end and names the place; re-read those and every reference near changed REI3 code, since a shifted line still passes.
4. `go test ./...`, then `-provision check` and the tools against a test instance of the new release.

## Publication

- Public home: https://github.com/Apotessar/reimdall-mcp, copyright holder Apotessar. Commits there use the GitHub noreply address; the earlier local history stays private.
