# Components and licenses / Komponenten und Lizenzen

REImdall is licensed under [MIT](LICENSE). This file lists every third-party component and its license. The license texts are in [THIRD_PARTY_LICENSES](THIRD_PARTY_LICENSES), which is part of every release.

REImdall steht unter [MIT](LICENSE). Diese Datei listet jede Fremdkomponente mit ihrer Lizenz. Die Lizenztexte stehen in [THIRD_PARTY_LICENSES](THIRD_PARTY_LICENSES) und liegen jedem Release bei.

Status: **planned** = chosen, not yet in `go.mod` · **used** = in `go.mod` / release.

| Component | Version | License | Use | Status |
|---|---|---|---|---|
| [Go](https://go.dev) toolchain & standard library | 1.27.5 | BSD-3-Clause | build, runtime | used |
| [modelcontextprotocol/go-sdk](https://github.com/modelcontextprotocol/go-sdk) | 1.9.1 | Apache-2.0 (older parts MIT) | MCP protocol (Streamable HTTP, revision 2026-07-28) | used |
| [google/jsonschema-go](https://github.com/google/jsonschema-go) | 0.4.3 | MIT | tool input schemas (via go-sdk; direct for fixed value lists) | used |
| [yosida95/uritemplate](https://github.com/yosida95/uritemplate) v3 | 3.0.2 | BSD-3-Clause | indirect (go-sdk) | used |
| [segmentio/encoding](https://github.com/segmentio/encoding) | 0.5.4 | MIT | indirect (go-sdk) | used |
| [segmentio/asm](https://github.com/segmentio/asm) | 1.1.3 | MIT | indirect (go-sdk) | used |
| [golang.org/x/oauth2](https://pkg.go.dev/golang.org/x/oauth2) | 0.35.0 | BSD-3-Clause | indirect (go-sdk) | used |
| [golang.org/x/time](https://pkg.go.dev/golang.org/x/time) | 0.15.0 | BSD-3-Clause | indirect (go-sdk) | used |
| [golang.org/x/sync](https://pkg.go.dev/golang.org/x/sync) | 0.22.0 | BSD-3-Clause | indirect (pgx pool) | used |
| [jackc/puddle](https://github.com/jackc/puddle) v2 | 2.2.3 | MIT | indirect (pgx pool) | used |
| [jackc/pgx](https://github.com/jackc/pgx) v5 | 5.13.0 | MIT | PostgreSQL driver | used |
| [jackc/pgpassfile](https://github.com/jackc/pgpassfile) | 1.0.0 | MIT | indirect (pgx) | used |
| [jackc/pgservicefile](https://github.com/jackc/pgservicefile) | v0.0.0-20240606120523 | MIT | indirect (pgx) | used |
| [golang.org/x/text](https://pkg.go.dev/golang.org/x/text) | 0.41.0 | BSD-3-Clause | indirect (pgx) | used |
| [santhosh-tekuri/jsonschema](https://github.com/santhosh-tekuri/jsonschema) v6 | 6.0.3 | Apache-2.0 | **tests only** (validates version packages against the JSON Schema); not in the binary | used |
| [kardianos/service](https://github.com/kardianos/service) | 1.3.0 | Zlib | `-install`/`-start`/`-stop` service handling (as REI3) | used |
| [golang.org/x/sys](https://pkg.go.dev/golang.org/x/sys) | 0.41.0 | BSD-3-Clause | indirect (kardianos/service) | used |
| [REI3](https://github.com/r3-team/r3) source (dumper, per version package) | per REI3 tag | MIT | loads the application model with REI3's own loaders | planned |
| [REI3](https://github.com/r3-team/r3) UI texts (`www/langs/*`, derived from `www/comps`, `www/scripts.js`) | 3.13.5 | MIT | UI index `packages/ui/rei3-3.13.json` for `begriff_suchen` (texts in 12 languages, components, menu paths) | used |

Notes:
- The MCP Go SDK is moving from MIT to Apache-2.0; both are compatible with distributing REImdall under MIT, provided the license texts (and any NOTICE) are included.
- The dumper and the UI index contain REI3 material: REI3's copyright notice (Copyright (c) 2019-2026 Gabriel Victor Herbert) and MIT license text are in `THIRD_PARTY_LICENSES`.
- The banner `ci/REImdall_banner.jpg` was generated with Google AI. The original PNG carries Google's C2PA provenance record; the JPG (dark background added) does not. / Das Banner `ci/REImdall_banner.jpg` wurde mit Google-KI erzeugt. Das Original (PNG) enthält Googles C2PA-Herkunftsnachweis, die JPG-Fassung (dunkler Hintergrund ergänzt) nicht.
