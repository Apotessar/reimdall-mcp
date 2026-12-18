# REImdall

> *The sentinel for your REI3 development instances. Sounds the Gjallarhorn before Ragnarök hits production.*

**Status:** Alpha – nutzbar, Änderungen jederzeit möglich · alpha – usable, may change at any time  
**Lizenz / License:** [MIT](LICENSE) · [COMPONENTS.md](COMPONENTS.md) · [BENCHMARK.md](BENCHMARK.md) · [CLIENTS.md](CLIENTS.md)

REImdall ist ein unabhängiges Projekt und nicht mit den Entwicklern von REI3 verbunden. · REImdall is an independent project and not affiliated with the developers of REI3.

[Deutsch](#deutsch) · [English](#english)

---

## Deutsch

![REImdall: Wächter mit Horn und Rabe](ci/REImdall_banner.jpg)

### Einleitung

REImdall ist ein MCP-Server, über den ein KI-Assistent eine laufende [REI3](https://rei3.de)-Instanz analysiert – **nur lesend und von außen**. Er bereitet das Anwendungsmodell, den Code, das Log und den Betriebszustand so auf, dass ein Modell Fragen wie diese in wenigen Schritten beantwortet:

- Warum lässt sich dieser Auftrag nicht speichern, warum ist diese Liste leer?
- Welche Funktion hat den Fehler im Log ausgelöst, und auf welcher Zeile?
- Was wurde seit der letzten Version im Builder geändert, und ist es geprüft?
- Läuft der Betrieb sauber: Zeitpläne, Warteschlangen, Knoten, Einstellungen?

REImdall läuft als einzelne Go-Binärdatei neben REI3 auf demselben Host und spricht MCP über Streamable HTTP.

### Vorteile

- **Audit ohne Transferdatei und ohne SQL-Zugriff.** Ohne REImdall kann ein Modell eine REI3-Anwendung nur auditieren, wenn es eine Transferdatei oder direkten SQL-Zugriff auf die Datenbank bekommt. Eine Transferdatei zeigt zudem nur die Anwendung selbst, nicht Log, Einstellungen und Zustand der Instanz. REImdall macht REI3 in seiner ganzen Komplexität zugänglich: Modell, Code, Rechte, Oberfläche und Betrieb, nur lesend und ohne Datensätze.
- **Weniger Aufwand für das Modell.** Im [Benchmark](BENCHMARK.md#deutsch) brauchte ein KI-Agent mit REImdall weniger als die Hälfte der Eingabetokens und rund ein Drittel bis vier Fünftel weniger Zeit als mit Transferdatei und REI3-Quellcode.
- **Sicht auf den laufenden Betrieb.** Log, Zeitpläne, Warteschlangen, Einstellungen und Datenbankzustand sind ohne REImdall für ein Modell gar nicht erreichbar.
- **Vorbereitete Sichten statt Rohdaten.** Aufrufwege über Module hinweg, wirksame Rechte je Rolle, Feldzustände wie im Browser, aufgelöste UUIDs und Indexnamen, Abgleich Modell ↔ Datenbank.
- **REI3-Wissen eingebaut.** Ein Kurzhandbuch je REI3-Release, aus dem REI3-Quellcode belegt, erklärt Fehlercodes, Log-Einträge und Befunde direkt in der Antwort.
- **Änderungskontrolle.** REImdall erkennt jede inhaltliche Änderung im Builder, prüft gezielt das Geänderte und führt ein Abnahmepaket je Modul.
- **Sicher durch Bauart.** Eigene PostgreSQL-Rollen mit Spaltenrechten nach Positivliste; REImdall kann nicht schreiben und meldet sich nie in REI3 an.
- **Für lokale Modelle geeignet.** Kompakte Textantworten (höchstens 16 000 Zeichen) halten den Kontext meist unter 50 000 Tokens.

### Einschränkungen

- **Nur lesend.** REImdall findet und erklärt Fehler, behebt sie aber nicht. Änderungen macht ein Mensch im REI3-Builder.
- **Ein Host, eine Instanz.** REImdall läuft auf dem Host der REI3-Instanz und liest genau diese. Ein zentraler REImdall für entfernte REI3-Server ist nicht vorgesehen: Die interne Rolle `konfig` darf `instance.config` ganz lesen, die Begrenzung auf freigegebene Einstellungen erzwingt der Code, nicht die Datenbank. Auf dem REI3-Host liegt ohnehin REI3s eigene `config.json` mit vollen Datenbankrechten; auf einem fremden Host wäre das ein Weg zu `tokenSecret`.
- **Werte von Vorgabedatensätzen.** Die Rolle `review` darf Preset-Werte lesen; sie können Zugangsdaten enthalten. REImdall zeigt sie nur einzeln (`relation_zeigen vorgabe=…`), gekürzt auf 40 Zeichen und nie bei verschlüsselten oder nach Geheimnis klingenden Attributen (`key`, `token`, `secret`, `pass` …). Wem das nicht reicht, der nimmt `app.preset_value.value` aus der Positivliste.
- **REI3 ab 3.13**, jedes Feature-Release erst mit passendem Versionspaket. Ohne Paket verweigern alle Werkzeuge außer `status_abrufen` die Arbeit.
- **Anmeldung nur mit Bearer-Tokens**; OAuth folgt später. Benachrichtigungen per Abo gibt es nicht, weil der Server ohne Sitzungen arbeitet – stattdessen `-wache`.
- **Sprache:** REImdall „hört“ auf Deutsch. Werkzeugnamen, Parameter, Suchbegriffe, Handbuch und Ausgaben sind deutsch (Ausnahme: `begriff_suchen` findet REI3-Oberflächentexte in 12 Sprachen); der englische Teil dieser README ist nur eine Übersetzung der Dokumentation. Fragen an den KI-Assistenten sind in jeder Sprache möglich, die das Modell beherrscht.
- **Getestet** mit Claude Code 2.1.352 und Qwen Code 0.29.8 unter Linux und REI3 3.13.5; Windows-Clients sind ungetestet.

### Installation

REImdall wird wie REI3 unter Linux installiert, auf demselben Host.

**1. Dateien und Dienst**

`reimdall_x64_linux.tar.gz` und `SHA256SUMS` von der [Release-Seite](https://github.com/Apotessar/reimdall-mcp/releases) laden (selbst bauen: siehe [Entwicklung](#entwicklung)), dann:

```sh
sha256sum -c SHA256SUMS
sudo mkdir -p /opt/reimdall && sudo tar xzf reimdall_x64_linux.tar.gz -C /opt/reimdall
cd /opt/reimdall
sudo cp config_template.json config.json && sudo chmod 600 config.json
sudo ./reimdall -install && sudo systemctl start reimdall   # nach Schritt 2 und 3
```

Weitere Parameter wie bei REI3: `-run` (Vordergrund), `-debug` (jede HTTP-Anfrage protokollieren, nie den Token), `-uninstall`, `-start`, `-stop`, `-servicename`, `-config`, `-version`. Ohne Zertifikat erzeugt REImdall ein selbstsigniertes in `data/`.

**2. Leserollen anlegen**

Je Profil (`betrieb`, `review`, intern `konfig`) eine Gruppenrolle mit Spaltenrechten aus dem Versionspaket und zwei Login-Rollen für die Passwort-Rotation:

```sh
./reimdall -provision plan                                  # SQL anzeigen, ändert nichts
sudo -u postgres ./reimdall -provision apply                # Rollen anlegen, Passwörter einmalig ausgeben
./reimdall -provision check -instance dev                   # Rechte und Negativtests prüfen
sudo -u postgres ./reimdall -provision rotate -profile betrieb           # neues Passwort auf der zweiten Login-Rolle
sudo -u postgres ./reimdall -provision rotate -finish -profile betrieb   # danach alte Rolle sperren
sudo -u postgres ./reimdall -provision remove               # Rollen entfernen
```

Die Verbindung läuft über `localhost`; die übliche Zeile `host all all 127.0.0.1/32 scram-sha-256` in `pg_hba.conf` genügt.

**3. `config.json`**

- `instances`: genau eine Instanz mit Datenbank, Passwörtern aus `-provision apply`, `/status`-URL und REI3-Verzeichnissen. `konfig` wird wie die anderen Profile eingetragen, aber keinem Token zugewiesen.
- `auth.tokens`: benannte Tokens (`openssl rand -hex 32`) mit ihren Profilen. Ein Token sieht nur die Werkzeuge seiner Profile; jeder Aufruf landet mit dem Token-Namen in `log/audit.log`.
- `private_mode` (Standard `true`): blendet in `log_suche` Nutzdaten aus, die REI3 bei Log-Level 3 schreibt, und kürzt IP-Adressen. `false` nur für ein lokales Modell, dessen Nutzer ohnehin Administratoren sind. Passwortfelder und Query-Strings bleiben immer maskiert.

**4. MCP-Client verbinden**

Endpunkt `https://<host>:8443/mcp`, Header `Authorization: Bearer <token>`. Protokollrevision 2026-07-28, für heutige Clients (Qwen Code, opencode) auch 2025-11-25. Der Client muss dem selbstsignierten Zertifikat `data/cert.crt` vertrauen (`NODE_EXTRA_CA_CERTS`). Schritt für Schritt für Claude Code und Qwen Code unter Linux und Windows, mit Verbindungstest und Fehlerbildern: [CLIENTS.md](CLIENTS.md#deutsch).

**Wache am Entwicklerrechner** (optional): dieselbe Binärdatei meldet Befunde der Stufe FEHLER als Desktop-Meldung, sobald im Builder 30 s nicht mehr gespeichert wurde – ohne LLM.

```sh
export REIMDALL_TOKEN=…   # Token mit Profil review
./reimdall -wache https://<host>:8443/mcp -ca reimdall-ca.crt   # -interval 15s, -no-notify
```

`reimdall-ca.crt` ist `data/cert.crt` vom Server. Die Wache gibt es nur für Linux; Desktop-Meldungen über `notify-send`.

### Werkzeuge

| Werkzeug | Profil | Zweck |
|---|---|---|
| `status_abrufen` | alle | Version, Wartungs-/Builder-Modus, Größe der Datenbank, wartende Sperren, Knoten, Versionsfreigabe |
| `handbuch_lesen` | alle | REI3-Kurzhandbuch: 33 Themen, Analysewege `weg_*` (auch als MCP-Prompts), Suchbegriffe wie `wartung` oder `api` |
| `begriff_suchen` | alle | Texte der REI3-Oberfläche in 12 Sprachen mit Menüpfad |
| `gesundheit_pruefen` | betrieb | Gesamtbild in einem Aufruf: Status, Zeitpläne, Warteschlangen, Log der letzten 24 h, letzter Import |
| `log_suche` | betrieb | REI3-Log mit Klassifizierung, zusammengefassten Wiederholungen, aufgelösten Objekten und nächstem Analyseschritt |
| `zeitplaene_ueberfaellig` | betrieb | Zeitpläne und System-Tasks, die scheitern, überfällig sind oder nie liefen; auf Wunsch alle mit letztem Lauf, auch je Modul |
| `spools_haengend` | betrieb | Warteschlangen (Mail, REST, Dateien, Dokumente, Codes, DB-Sync), nur Metadaten |
| `dateien_auflisten` | betrieb | REI3-Verzeichnisse mit Name, Größe, Zeit, SHA-256 – nie Inhalte |
| `objekt_aufloesen` | betrieb | `ind_`/`fk_`/`pk_`/`trg_`-Namen, sonstige Regelnamen (auch auf REI3-eigenen Tabellen) und UUIDs aus Fehlermeldungen |
| `einstellungen_zeigen` | betrieb | ausgewählte REI3-Einstellungen mit Abweichungen vom Standard, Mail-Konten, LDAP-Verbindungen und OAuth-Clients, Geheimnisse nie |
| `modul_karte` | review | Module und ihre Abhängigkeiten; je Modul die Landkarte mit Startformular, Menübaum, Funktionen ohne Aufrufer, Vorgaben, Richtlinien, Verschlüsselung, Schreibzugriffen und Formularwegen; alle Attribute, Indexe, Feldarten, Pflichtfelder, genutzte REI3-Funktionen und fehlende Übersetzungen; Suche über alle Module; größte Tabellen |
| `aufrufweg` | review | Aufrufwege über alle Module: Formular → Frontend → Backend → Trigger, vorwärts und rückwärts |
| `funktion_zeigen` | review | Backend-Funktion mit Code wie in Fehlermeldungen nummeriert, Aufrufern, Schreibzielen, Triggern |
| `frontend_funktion_zeigen` | review | Frontend-Funktion mit aufgelösten Verweisen, Auslösern und `call_backend`-Prüfung |
| `relation_zeigen` | review | Relation mit Attributen, Indexen, Triggern, Richtlinien, Vorgabedatensätzen |
| `formular_zeigen` | review | Formular: Feldbaum, Feldzustand je Rolle, Zustandsregeln, Auslöser, Schreibwege, Auffälligkeiten |
| `abfrage_zeigen` | review | Abfragen mit denselben Aliasen wie im SQL eines Ladefehlers, Filtern (auch nur solche mit Benutzerbezug) und Unterabfragen |
| `rollenmatrix` | review | wirksame Rechte je Rolle auf Relationen, Attribute, APIs, Sammlungen, Menüs |
| `modell_abgleich` | review | REI3-Modell gegen PostgreSQL: Änderungen am Builder vorbei |
| `hilfe_zeigen` | review | Hilfeseiten eines Moduls mit Abdeckung |
| `dokument_zeigen` | review | PDF-Vorlagen mit Quelle und Erzeugern |
| `verwendung` | review | wo ein Modell-Element verwendet wird; Freitextsuche im Code |
| `objekt_zeigen` | review | ein Modell-Element mit Herkunft, Bestandteilen und Verweisen; `format=json` für Programme |
| `aenderungen` | review | Änderungen im Builder seit einem Merkpunkt oder seit der Modulversion, mit gezielten Prüfungen; auch als Ressource `reimdall://aenderungen` |
| `abnahme_zeigen` / `abnahme_markieren` | review | Abnahmepaket je Modul mit Prüfstatus; Markierungen nur in REImdall, nie in REI3 |

Die vollständigen Beschreibungen und Parameter liefert der Server selbst (`tools/list`). Befunde verweisen über `deutung` auf Erklärungen aus dem Handbuch; Zeiten sind Ortszeit des REI3-Hosts. Ein unbekannter Modulname ergibt eine Fehlermeldung mit allen Modulnamen.

### Entwicklung

Go; Regeln für Mitwirkende und KI-Agenten in [AGENTS.md](AGENTS.md), dort auch die Prüfliste für ein neues REI3-Release. Je REI3-Feature-Release gibt es ein Versionspaket (`packages/`, Format als JSON Schema in `schema/`), erzeugt mit den Skripten unten und geprüft mit `go test`.

```sh
go vet ./... && go test ./...
python3 handbook/build.py 3.13 --rei3 /pfad/r3-v3.13.5   # Handbuch ins Versionspaket, prüft alle Verweise auf den REI3-Quellcode
python3 ui/build.py 3.13 --rei3 /pfad/r3-v3.13.5         # UI-Index für begriff_suchen
ci/release.sh 0.1.0-alpha /tmp/release                   # Tests, Linux-Paket und Prüfsumme
```

### Lizenz

REImdall und die Versionspakete stehen unter der [MIT-Lizenz](LICENSE). Fremdkomponenten und ihre Lizenzen: [COMPONENTS.md](COMPONENTS.md), Lizenztexte: [THIRD_PARTY_LICENSES](THIRD_PARTY_LICENSES).

### Danke

REImdall steht auf den Schultern dieser Projekte:

- [REI3](https://rei3.de) von Gabriel Victor Herbert und dem [r3-team](https://github.com/r3-team/r3) – die Plattform, ihr offener Quellcode und ihre Dokumentation sind die Grundlage für das Handbuch und den UI-Index.
- [Model Context Protocol](https://modelcontextprotocol.io) und das [MCP Go SDK](https://github.com/modelcontextprotocol/go-sdk).
- [pgx](https://github.com/jackc/pgx) von Jack Christensen für PostgreSQL.
- [kardianos/service](https://github.com/kardianos/service) für den Dienstbetrieb.
- [jsonschema-go](https://github.com/google/jsonschema-go) und [santhosh-tekuri/jsonschema](https://github.com/santhosh-tekuri/jsonschema) für Schemas und deren Prüfung.
- [Go](https://go.dev) und [PostgreSQL](https://www.postgresql.org).
- [Qwen Code](https://github.com/QwenLM/qwen-code) als Testclient und für den Benchmark.

---

## English

### Introduction

REImdall is an MCP server that lets an AI assistant analyse a running [REI3](https://rei3.de) instance – **read-only and from the outside**. It prepares the application model, code, log and operating state so that a model answers questions like these in a few steps:

- Why can't this order be saved, why is this list empty?
- Which function caused the error in the log, and on which line?
- What changed in the Builder since the last version, and has it been reviewed?
- Is operation healthy: schedules, queues, nodes, settings?

REImdall is a single Go binary that runs next to REI3 on the same host and speaks MCP over Streamable HTTP.

> **Language:** REImdall itself speaks German only. Tool names, parameters, search terms, handbook and output are German (exception: `begriff_suchen` finds REI3 UI texts in 12 languages); this English section only translates the documentation. You can ask your AI assistant in any language the model handles; it has to call REImdall with German terms and translate the answers.

### Benefits

- **Audits without a transfer file or SQL access.** Without REImdall, a model can only audit a REI3 application if it is given a transfer file or direct SQL access to the database. A transfer file also shows only the application itself, not the log, settings and state of the instance. REImdall opens up REI3 in all its complexity: model, code, permissions, user interface and operation, read-only and without data records.
- **Less effort for the model.** In the [benchmark](BENCHMARK.md#english) an AI agent with REImdall used less than half the input tokens and took roughly a third to four fifths less time than with a transfer file and the REI3 source code.
- **Insight into live operation.** Without REImdall, a model cannot reach the log, schedules, queues, settings or database state at all.
- **Prepared views instead of raw data.** Call paths across modules, effective rights per role, field states as computed in the browser, resolved UUIDs and index names, model ↔ database comparison.
- **REI3 knowledge built in.** A short handbook per REI3 release, backed by the REI3 source, explains error codes, log entries and findings right in the answer.
- **Change control.** REImdall detects every content change in the Builder, checks exactly what changed and keeps an acceptance package per module.
- **Safe by design.** Dedicated PostgreSQL roles with column grants from an allow-list; REImdall cannot write and never logs in to REI3.
- **Suited to local models.** Compact text answers (at most 16,000 characters) keep the context mostly below 50,000 tokens.

### Restrictions

- **Read-only.** REImdall finds and explains errors but does not fix them. Changes are made by a human in the REI3 Builder.
- **One host, one instance.** REImdall runs on the host of the REI3 instance and reads exactly that one. A central REImdall for remote REI3 servers is not supported: the internal role `konfig` may read all of `instance.config`, and the limit to approved settings is enforced in code, not in the database. On the REI3 host, REI3's own `config.json` with full database rights is present anyway; on another host this would be a path to `tokenSecret`.
- **Preset values.** The `review` role may read preset values; they may contain credentials. REImdall shows them only one at a time (`relation_zeigen vorgabe=…`), clipped to 40 characters, and never for encrypted or secret-sounding attributes (`key`, `token`, `secret`, `pass` …). If that is not enough, remove `app.preset_value.value` from the allow-list.
- **REI3 3.13 and later**, each feature release only with a matching version package. Without one, every tool except `status_abrufen` refuses to work.
- **Bearer tokens only**; OAuth will follow. There are no subscription notifications because the server is sessionless – use `-wache` instead.
- **Tested** with Claude Code 2.1.352 and Qwen Code 0.29.8 on Linux and REI3 3.13.5; Windows clients are untested.

### Installation

REImdall is installed like REI3 on Linux, on the same host.

**1. Files and service**

Download `reimdall_x64_linux.tar.gz` and `SHA256SUMS` from the [releases page](https://github.com/Apotessar/reimdall-mcp/releases) (to build it yourself see [Development](#development)), then:

```sh
sha256sum -c SHA256SUMS
sudo mkdir -p /opt/reimdall && sudo tar xzf reimdall_x64_linux.tar.gz -C /opt/reimdall
cd /opt/reimdall
sudo cp config_template.json config.json && sudo chmod 600 config.json
sudo ./reimdall -install && sudo systemctl start reimdall   # after steps 2 and 3
```

Further flags as in REI3: `-run` (foreground), `-debug` (log every HTTP request, never the token), `-uninstall`, `-start`, `-stop`, `-servicename`, `-config`, `-version`. Without a certificate REImdall creates a self-signed one in `data/`.

**2. Create the read-only roles**

Per profile (`betrieb`, `review`, internal `konfig`) one group role with column grants from the version package and two login roles for password rotation:

```sh
./reimdall -provision plan                                  # print SQL, changes nothing
sudo -u postgres ./reimdall -provision apply                # create roles, print passwords once
./reimdall -provision check -instance dev                   # verify grants and negative tests
sudo -u postgres ./reimdall -provision rotate -profile betrieb           # new password on the second login role
sudo -u postgres ./reimdall -provision rotate -finish -profile betrieb   # then disable the old role
sudo -u postgres ./reimdall -provision remove               # drop the roles
```

The connection uses `localhost`; the usual `host all all 127.0.0.1/32 scram-sha-256` line in `pg_hba.conf` is enough.

**3. `config.json`**

- `instances`: exactly one instance with database, passwords from `-provision apply`, `/status` URL and REI3 directories. `konfig` is entered like the other profiles but assigned to no token.
- `auth.tokens`: named tokens (`openssl rand -hex 32`) with their profiles. A token sees only the tools of its profiles; every call is written with the token name to `log/audit.log`.
- `private_mode` (default `true`): hides in `log_suche` the payloads REI3 writes at log level 3 and shortens IP addresses. Use `false` only for a local model whose users are administrators anyway. Password fields and query strings are always masked.

**4. Connect an MCP client**

Endpoint `https://<host>:8443/mcp`, header `Authorization: Bearer <token>`. Protocol revision 2026-07-28, for current clients (Qwen Code, opencode) also 2025-11-25. The client must trust the self-signed certificate `data/cert.crt` (`NODE_EXTRA_CA_CERTS`). Step by step for Claude Code and Qwen Code on Linux and Windows, with a connection test and troubleshooting: [CLIENTS.md](CLIENTS.md#english).

**Watch on the developer's machine** (optional): the same binary reports FEHLER findings as desktop notifications once nothing has been saved in the Builder for 30 s – no LLM involved.

```sh
export REIMDALL_TOKEN=…   # token with profile review
./reimdall -wache https://<host>:8443/mcp -ca reimdall-ca.crt   # -interval 15s, -no-notify
```

`reimdall-ca.crt` is `data/cert.crt` from the server. The watch is available for Linux only; desktop notifications via `notify-send`.

### Tools

Tool names, parameters, search terms and output are German (see [Introduction](#introduction)).

| Tool | Profile | Purpose |
|---|---|---|
| `status_abrufen` | all | version, maintenance/Builder mode, database size, waiting locks, nodes, version gate |
| `handbuch_lesen` | all | short REI3 handbook: 33 topics, analysis paths `weg_*` (also as MCP prompts), search terms such as `wartung` or `api` |
| `begriff_suchen` | all | REI3 UI texts in 12 languages with menu path |
| `gesundheit_pruefen` | betrieb | overall picture in one call: status, schedules, queues, last 24 h of log, last import |
| `log_suche` | betrieb | REI3 log with classification, grouped repeats, resolved objects and next analysis step |
| `zeitplaene_ueberfaellig` | betrieb | schedules and system tasks that fail, are overdue or never ran; optionally all with their last run, also per module |
| `spools_haengend` | betrieb | queues (mail, REST, files, documents, codes, DB sync), metadata only |
| `dateien_auflisten` | betrieb | REI3 directories with name, size, time, SHA-256 – never contents |
| `objekt_aufloesen` | betrieb | `ind_`/`fk_`/`pk_`/`trg_` names, other constraint names (also on REI3's own tables) and UUIDs from error messages |
| `einstellungen_zeigen` | betrieb | selected REI3 settings and their deviations from the defaults, mail accounts, LDAP connections and OAuth clients, never secrets |
| `modul_karte` | review | modules and their dependencies; per module the map with start form, menu tree, functions without callers, presets, policies, encryption, data writes and form links; all attributes, indexes, field kinds, required fields, REI3 functions used and missing translations; search across all modules; largest tables |
| `aufrufweg` | review | call paths across all modules: form → frontend → backend → trigger, forward and backward |
| `funktion_zeigen` | review | backend function with code numbered as in error messages, callers, write targets, triggers |
| `frontend_funktion_zeigen` | review | frontend function with resolved references, triggers and `call_backend` check |
| `relation_zeigen` | review | relation with attributes, indexes, triggers, policies, presets |
| `formular_zeigen` | review | form: field tree, field state per role, state rules, triggers, write paths, findings |
| `abfrage_zeigen` | review | queries with the same aliases as in the SQL of a load error, filters (optionally only those evaluating the user) and sub queries |
| `rollenmatrix` | review | effective rights per role on relations, attributes, APIs, collections, menus |
| `modell_abgleich` | review | REI3 model vs. PostgreSQL: changes made around the Builder |
| `hilfe_zeigen` | review | help pages of a module with coverage |
| `dokument_zeigen` | review | PDF templates with source and creators |
| `verwendung` | review | where a model element is used; free-text search in code |
| `objekt_zeigen` | review | one model element with origin, parts and references; `format=json` for programs |
| `aenderungen` | review | Builder changes since a checkpoint or since the module version, with targeted checks; also as resource `reimdall://aenderungen` |
| `abnahme_zeigen` / `abnahme_markieren` | review | acceptance package per module with review status; marks stay in REImdall, never in REI3 |

The server itself provides full descriptions and parameters (`tools/list`). Findings refer via `deutung` to explanations from the handbook; times are local time of the REI3 host. An unknown module name returns an error listing all module names.

### Development

Go; rules for contributors and AI agents in [AGENTS.md](AGENTS.md), including the checklist for a new REI3 release. Each REI3 feature release has a version package (`packages/`, format as JSON Schema in `schema/`), built with the scripts below and checked by `go test`.

```sh
go vet ./... && go test ./...
python3 handbook/build.py 3.13 --rei3 /path/r3-v3.13.5   # handbook into the version package, checks all references into the REI3 source
python3 ui/build.py 3.13 --rei3 /path/r3-v3.13.5         # UI index for begriff_suchen
ci/release.sh 0.1.0-alpha /tmp/release                   # tests, Linux package and checksum
```

### License

REImdall and its version packages are licensed under the [MIT License](LICENSE). Third-party components and their licenses: [COMPONENTS.md](COMPONENTS.md), license texts: [THIRD_PARTY_LICENSES](THIRD_PARTY_LICENSES).

### Thanks

REImdall stands on the shoulders of these projects:

- [REI3](https://rei3.de) by Gabriel Victor Herbert and the [r3-team](https://github.com/r3-team/r3) – the platform, its open source code and its documentation are the basis of the handbook and the UI index.
- [Model Context Protocol](https://modelcontextprotocol.io) and the [MCP Go SDK](https://github.com/modelcontextprotocol/go-sdk).
- [pgx](https://github.com/jackc/pgx) by Jack Christensen for PostgreSQL.
- [kardianos/service](https://github.com/kardianos/service) for running as a service.
- [jsonschema-go](https://github.com/google/jsonschema-go) and [santhosh-tekuri/jsonschema](https://github.com/santhosh-tekuri/jsonschema) for schemas and their validation.
- [Go](https://go.dev) and [PostgreSQL](https://www.postgresql.org).
- [Qwen Code](https://github.com/QwenLM/qwen-code) as test client and for the benchmark.
