# Benchmark: KI-Agent mit und ohne REImdall / AI agent with and without REImdall

[Deutsch](#deutsch) · [English](#english)

---

## Deutsch

Stand: 11.12.2026 · REImdall-Stand: Commit `897b20b` · REI3 3.13.5

### Frage

Wie viel Aufwand spart REImdall einem KI-Agenten bei typischen Analysefragen zu einer REI3-Instanz, und wird die Antwort dabei schlechter oder besser?

### Aufbau

| | |
|---|---|
| Agent | [Qwen Code](https://github.com/QwenLM/qwen-code) 0.29.8, headless (`qwen -p`), lokales Modell `qwen3.8-flash-next` (Kontextfenster 512k) |
| Arm **mit** | REImdall als einziger MCP-Server, verbunden mit einer REI3-Entwicklungsinstanz |
| Arm **ohne** | kein MCP-Server; im Arbeitsverzeichnis liegen die Transferdateien der betroffenen Anwendungen und der REI3-Quellcode 3.13.5. Kein Zugriff auf Instanz, Datenbank oder Log. |
| Wiederholungen | 3 je Frage und Arm (24 Läufe), Reihenfolge der Arme verschränkt |
| Gleiche Bedingungen | gleiche Frage (nur der Satz zur Datenquelle unterscheidet sich), jeder Lauf in einem neuen, leeren Verzeichnis, automatische Notizen des Agenten abgeschaltet, Grenzen 100 Werkzeugaufrufe und 15 Minuten je Lauf (in keinem Lauf erreicht) |

### Fragen

| | Frage | Art | erwartete Antwort |
|---|---|---|---|
| F1 | „Im Formular *auftraege* lassen sich neue Aufträge nicht speichern, und der Knopf *Test* tut nichts. Warum?“ | Fehlersuche in einer kleinen Testanwendung mit eingebauten Fehlern | Pflichtfeld per Zustandsregel verborgen (NOT NULL verletzt); aufgerufene Backend-Funktion nicht für das Frontend freigegeben, Fehler im JavaScript verschluckt |
| F2 | „Die Liste *Aufträge* ist immer leer, obwohl es Aufträge gibt. Warum?“ | Fehlersuche, gleiche Testanwendung | Listenfilter auf eine Variable, die nie gesetzt wird |
| F3 | „Ein externes System ruft per POST eine API auf und bekommt HTTP 503. Was passiert der Reihe nach, welche Ursachen kommen in Frage, wo finde ich die tatsächliche?“ | Ablauf und Betrieb, große Anwendung (`lsw_tickets`, 107 Relationen, 171 Backend-Funktionen) | Ablauf des API-Aufrufs, Wege zu 503 (u. a. verzögerte Trigger beim COMMIT), Ursache im Server-Log |
| F4 | „Prüfe alle Frontend-Funktionen, die per `call_backend` Backend-Funktionen aufrufen: Passt die Argumentzahl zur Signatur, ist die Funktion für das Frontend freigegeben?“ | Code-Review über ein ganzes Modul (64 Aufrufstellen) | keine Abweichung (Fallen: Parameter mit DEFAULT, Aufrufe in andere Module) |

### Ergebnisse

Mittelwert ± Standardabweichung über 3 Läufe. *Prompt-Tokens* = Summe der Eingabetokens aller Modellschritte (Maß für Rechenaufwand und Kosten); *Kontext* = größter einzelner Modellschritt.

| Frage | Arm | Werkzeugaufrufe | Prompt-Tokens | Kontext | Laufzeit | Antwort richtig |
|---|---|---|---|---|---|---|
| F1 | mit | 17 ± 3 | 163k ± 26k | 23k ± 2k | 43 ± 5 s | 3 / 3 |
| | ohne | 79 ± 10 | 4 785k ± 739k | 119k ± 11k | 234 ± 19 s | 3 / 3 |
| F2 | mit | 29 ± 3 | 323k ± 32k | 29k ± 1k | 60 ± 4 s | 3 / 3 |
| | ohne | 57 ± 7 | 1 975k ± 522k | 73k ± 4k | 157 ± 12 s | 3 / 3 |
| F3 | mit | 42 ± 9 | 795k ± 231k | 74k ± 16k | 151 ± 21 s | 3 / 3, Log geprüft ¹ |
| | ohne | 69 ± 6 | 3 817k ± 339k | 128k ± 14k | 293 ± 9 s | 3 / 3, ohne Log ¹ |
| F4 | mit | 20 ± 2 | 362k ± 92k | 44k ± 3k | 88 ± 13 s | 3 / 3 |
| | ohne | 46 ± 14 | 1 348k ± 921k | 62k ± 14k | 167 ± 37 s | 3 / 3 |

Mit REImdall gegenüber ohne:

| | F1 | F2 | F3 | F4 |
|---|---|---|---|---|
| Werkzeugaufrufe | −78 % | −49 % | −39 % | −57 % |
| Prompt-Tokens | −97 % | −84 % | −79 % | −73 % |
| Kontext | −81 % | −60 % | −42 % | −29 % |
| Laufzeit | −82 % | −62 % | −48 % | −47 % |

¹ F3: Mit REImdall nennt der Agent den konkreten verzögerten Trigger der Anwendung und prüft das Log der Instanz (keine abgebrochenen API-Aufrufe → der 503 entsteht vermutlich vor REI3). Ohne REImdall kann er das Log nicht sehen, leitet aber aus dem Quellcode alle Wege zu 503 her – vollständiger als REImdalls Handbuch zu diesem Zeitpunkt, das daraufhin korrigiert wurde.

### Einordnung

- **Richtigkeit:** Bei diesen Fragen fand der Agent die Ursachen in beiden Armen. REImdall verbessert also vor allem den Weg dorthin, nicht nur das Ergebnis. Bei Fragen zum laufenden Betrieb (Log, Zeitpläne, Einstellungen, Datenbankzustand) fehlt dem Arm ohne REImdall die Grundlage ganz.
- **Aufwand:** Ohne REImdall durchsucht der Agent Transferdatei und Quellcode mit Shell-Befehlen und liest große JSON-Ausschnitte; der Kontext wächst auf über 100k Tokens. Mit REImdall bekommt er vorbereitete Sichten (Landkarte, Prüfzeilen, aufgelöste Namen) und bleibt meist unter 50k – wichtig für Modelle mit kleinerem Kontextfenster.
- **Streuung:** Ohne REImdall schwankt der Aufwand stärker (F4: 0,7 bis 2,4 Millionen Prompt-Tokens je Lauf).
- **Grenzen der Messung:** ein Modell, eine Instanz, vier Fragen, drei Wiederholungen. Die Richtigkeit ist gegen die bekannten, eingebauten Fehler geprüft, nicht blind bewertet. F1 und F2 nutzen eine kleine Testanwendung, F3 und F4 eine große.

### Komplexe Aufgabe (zwei Agenten)

Frage: „Erkläre mir schrittweise wie ich meine Anwendung an den REI3 Nachrichtendienst anschliessen kann. Meine Anwendung ist eine REI3 Anwendung auf einem anderem Server.“ Der Nachrichtendienst ist eine eigene Anwendung mit API. Agenten: Claude Code (`claude-opus-5-5`) und Qwen Code wie oben, je 3 Läufe pro Arm (12.12.2026). Qualität nach 12 vorab festgelegten Kriterien.

| Agent | Arm | Werkzeugaufrufe | Prompt-Tokens | Kontext | Laufzeit | Qualität |
|---|---|---|---|---|---|---|
| Claude | mit | 51 ± 6 | 325k ± 22k | 95k ± 6k | 105 ± 7 s | 11,7 / 12 |
|  | ohne | 20 ± 3 | 678k ± 346k | 111k ± 13k | 161 ± 52 s | 10,5 / 12 |
| Qwen | mit | 49 ± 8 | 876k ± 131k | 64k ± 7k | 136 ± 6 s | 10,7 / 12 |
|  | ohne | 71 ± 6 | 3 482k ± 710k | 102k ± 9k | 222 ± 19 s | 10,5 / 12 |

| Mit REImdall gegenüber ohne | Claude | Qwen |
|---|---|---|
| Werkzeugaufrufe | +152 % | −31 % |
| Prompt-Tokens | −52 % | −75 % |
| Kontext | −15 % | −37 % |
| Laufzeit | −35 % | −39 % |

- **Ergebnis:** Alle 12 Antworten nennen den richtigen Anschlussweg; mit REImdall geht es schneller und mit weniger Tokens. Claude braucht dabei mehr, aber kleinere Aufrufe.
- **Nur mit REImdall sichtbar:** der Zustand der Instanz, hier ein aktiver Wartungsmodus, der den API-Benutzer aussperrt, und ein fehlendes Mail-Konto.
- **Grenzen:** eine Frage, nicht blind und von Claude bewertet. Unterschiede von rund einem Qualitätspunkt sind nicht belastbar.

---

## English

As of: 2026-12-11 · REImdall commit `897b20b` · REI3 3.13.5

### Question

How much effort does REImdall save an AI agent on typical analysis questions about a REI3 instance, and does the answer get worse or better?

### Setup

| | |
|---|---|
| Agent | [Qwen Code](https://github.com/QwenLM/qwen-code) 0.29.8, headless (`qwen -p`), local model `qwen3.8-flash-next` (512k context window) |
| Arm **with** | REImdall as the only MCP server, connected to a REI3 development instance |
| Arm **without** | no MCP server; the working directory holds the transfer files of the applications concerned and the REI3 3.13.5 source code. No access to the instance, database or log. |
| Repetitions | 3 per question and arm (24 runs), arms interleaved |
| Same conditions | same question (only the sentence about the data source differs), every run in a new empty directory, the agent's automatic notes disabled, limits of 100 tool calls and 15 minutes per run (never reached) |

### Questions

| | Question | Kind | Expected answer |
|---|---|---|---|
| Q1 | “New orders cannot be saved in form *auftraege*, and button *Test* does nothing. Why?” | troubleshooting in a small test application with built-in faults | required field hidden by a state rule (NOT NULL violated); called backend function not released for the frontend, error swallowed in JavaScript |
| Q2 | “List *Aufträge* is always empty although there are orders. Why?” | troubleshooting, same test application | list filter on a variable that is never set |
| Q3 | “An external system POSTs to an API and gets HTTP 503. What happens step by step, which causes are possible, where do I find the actual one?” | flow and operations, large application (`lsw_tickets`, 107 relations, 171 backend functions) | API call flow, paths to 503 (among them deferred triggers at COMMIT), cause in the server log |
| Q4 | “Check all frontend functions calling backend functions via `call_backend`: does the argument count match the signature, is the function released for the frontend?” | code review across a whole module (64 call sites) | no deviation (traps: parameters with DEFAULT, calls into other modules) |

### Results

Mean ± standard deviation over 3 runs. *Prompt tokens* = sum of input tokens over all model steps (measure of compute and cost); *context* = largest single model step.

| Question | Arm | Tool calls | Prompt tokens | Context | Duration | Correct |
|---|---|---|---|---|---|---|
| Q1 | with | 17 ± 3 | 163k ± 26k | 23k ± 2k | 43 ± 5 s | 3 / 3 |
| | without | 79 ± 10 | 4,785k ± 739k | 119k ± 11k | 234 ± 19 s | 3 / 3 |
| Q2 | with | 29 ± 3 | 323k ± 32k | 29k ± 1k | 60 ± 4 s | 3 / 3 |
| | without | 57 ± 7 | 1,975k ± 522k | 73k ± 4k | 157 ± 12 s | 3 / 3 |
| Q3 | with | 42 ± 9 | 795k ± 231k | 74k ± 16k | 151 ± 21 s | 3 / 3, log checked ¹ |
| | without | 69 ± 6 | 3,817k ± 339k | 128k ± 14k | 293 ± 9 s | 3 / 3, no log ¹ |
| Q4 | with | 20 ± 2 | 362k ± 92k | 44k ± 3k | 88 ± 13 s | 3 / 3 |
| | without | 46 ± 14 | 1,348k ± 921k | 62k ± 14k | 167 ± 37 s | 3 / 3 |

With REImdall compared to without:

| | Q1 | Q2 | Q3 | Q4 |
|---|---|---|---|---|
| Tool calls | −78 % | −49 % | −39 % | −57 % |
| Prompt tokens | −97 % | −84 % | −79 % | −73 % |
| Context | −81 % | −60 % | −42 % | −29 % |
| Duration | −82 % | −62 % | −48 % | −47 % |

¹ Q3: with REImdall the agent names the application's actual deferred trigger and checks the instance log (no aborted API requests → the 503 most likely arises before REI3). Without REImdall it cannot see the log but derives every path to 503 from the source code – more complete than REImdall's handbook at that point, which was corrected afterwards.

### Interpretation

- **Correctness:** for these questions the agent found the causes in both arms; REImdall mainly improves the way there. For questions about the running system (log, schedules, settings, database state) the arm without REImdall has no basis at all.
- **Effort:** without REImdall the agent searches transfer file and source code with shell commands and reads large JSON excerpts; its context grows beyond 100k tokens. With REImdall it gets prepared views (module map, check lines, resolved names) and mostly stays below 50k – important for models with a smaller context window.
- **Spread:** without REImdall the effort varies more (Q4: 0.7 to 2.4 million prompt tokens per run).
- **Limits:** one model, one instance, four questions, three repetitions. Correctness was checked against the known built-in faults, not rated blind. Q1 and Q2 use a small test application, Q3 and Q4 a large one.

### Complex task (two agents)

Question (asked in German): “Explain step by step how I can connect my application to the REI3 messaging service. My application is a REI3 application on another server.” The messaging service is a custom application with an API. Agents: Claude Code (`claude-opus-5-5`) and Qwen Code as above, 3 runs per arm (2026-12-12). Quality by 12 criteria fixed in advance.

| Agent | Arm | Tool calls | Prompt tokens | Context | Duration | Quality |
|---|---|---|---|---|---|---|
| Claude | with | 51 ± 6 | 325k ± 22k | 95k ± 6k | 105 ± 7 s | 11.7 / 12 |
|  | without | 20 ± 3 | 678k ± 346k | 111k ± 13k | 161 ± 52 s | 10.5 / 12 |
| Qwen | with | 49 ± 8 | 876k ± 131k | 64k ± 7k | 136 ± 6 s | 10.7 / 12 |
|  | without | 71 ± 6 | 3,482k ± 710k | 102k ± 9k | 222 ± 19 s | 10.5 / 12 |

| With REImdall compared to without | Claude | Qwen |
|---|---|---|
| Tool calls | +152 % | −31 % |
| Prompt tokens | −52 % | −75 % |
| Context | −15 % | −37 % |
| Duration | −35 % | −39 % |

- **Result:** all 12 answers describe the correct way to connect; with REImdall it is faster and takes fewer tokens. Claude makes more, but smaller calls.
- **Only visible with REImdall:** the state of the instance, here an active maintenance mode that locks out the API user, and a missing mail account.
- **Limits:** one question, not rated blind, rated by Claude. Differences of about one quality point are not reliable.
