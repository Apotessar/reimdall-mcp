# REI3 3.13 handbook for REImdall (German, for the model). Every statement is backed by the
# REI3 3.13.5 source; references in comments. Build: python3 handbook/build.py 3.13

CORE = [
    "Wartungs- und Builder-Modus sind normale Arbeitszustände; auf Entwicklungsinstanzen ist der Wartungsmodus oft dauerhaft aktiv. Nicht als Störung melden und nicht zum Abschalten raten.",
    "lizenzAktiv=false bei lizenzVerwendet=false ist normal (keine Lizenz hinterlegt, Logins unbegrenzt).",
    "Einmalige Zeitpläne laufen nach dem ersten Versuch – auch einem gescheiterten – nie wieder automatisch, auch nicht nach Neustart oder Knotenstart. Erneut nur manuell durch einen Admin oder bei einer Neuinstallation.",
    "Schreibt Code in eine Relation, laufen deren Trigger in derselben Transaktion; ein Fehler im Trigger erscheint als Fehler des Schreibenden. Trigger und Abhängigkeiten zeigen relation_zeigen und funktion_zeigen.",
    "Fällige Zeitpläne starten gleichzeitig, jede Funktion in eigener Transaktion: kein gemeinsamer Commit, ein Fehler rollt keine andere Funktion zurück; Wettläufe um dieselben Zeilen sind möglich.",
    "Erwartete Fehler (NOT NULL, fk_, ind_, 22P02, abort_show_message) sieht nur der Anwender; im Log stehen sie nur, wenn sie aus Zeitplänen oder anderem Hintergrund-Code kommen.",
    "Modul = Datenbankschema, Relation = Tabelle, Attribut = Spalte. ind_/fk_/pk_/trg_-Namen (auch Kurzform mit 8 Zeichen) mit objekt_aufloesen auflösen statt raten; log_suche löst sie bereits auf (objekte).",
    "Fehler kurz nach einem Modul-Import gehören meist zur Installation: Import-Zeitpunkt mit dateien_auflisten (transfer) prüfen.",
    "Korrekturvorschläge sind Entwürfe: vorher prüfen – Signaturen mit funktion_zeigen (auch modul=instance), Spalten mit relation_zeigen, API-Felder mit abfrage_zeigen, Regeln in praxis_backend. Ungeprüftes ausdrücklich als ungeprüft kennzeichnen.",
    "Felder 'deutung' in den Ausgaben stammen aus diesem Handbuch und haben Vorrang vor eigenen Vermutungen. Bei Unklarheit handbuch_lesen.",
]

TOPICS = {
    "glossar": {"title": "Begriffe", "text": """\
- **Instanz**: eine REI3-Installation mit eigener Datenbank; REImdall läuft auf demselben Host.
- **Modul (Anwendung)**: in PostgreSQL ein Schema mit dem Modulnamen (z. B. `lsw_tickets`). Modelldaten in `app.*`.
- **Relation / Attribut / Index**: Tabelle / Spalte / Index eines Moduls. Constraint-Namen tragen die Modell-ID: `pk_<relation-id>`, `fk_<attribut-id>`, `ind_<index-id>`.
- **Backend-Funktion** (pgFunction): PL/pgSQL im Modulschema. REI3 ersetzt Platzhalter vor `CREATE FUNCTION`; `funktion_zeigen` zeigt den Code so, wie er läuft. Zeilennummern in `CONTEXT: … line N` beziehen sich darauf und entsprechen den Zeilen im Builder-Editor, wenn man die Zeile mit `$BODY$` als Zeile 1 zählt (Vorlage `www/comps/shared/templates.js` 56–57; auf Dev geprüft am 10.12.2026).
- **Frontend-Funktion**: JavaScript im Browser; erscheint nie im Server-Log.
- **Trigger**: Backend-Funktion mit `RETURNS TRIGGER`, an eine Relation gebunden.
- **Zeitplan**: Intervall an einer Backend-Funktion (`app.pg_function_schedule`), Zustand in `instance.schedule`.
- **System-Task**: eingebaute Aufgabe von REI3 (`instance.task`), z. B. Mailversand, Aufräumen.
- **Spool**: Warteschlange (Mail, REST, Dateien, Dokumente, Codes, DB-Sync), abgearbeitet von System-Tasks.
- **Knoten / Cluster-Master**: ein REI3-Prozess; Modul-Zeitpläne und die meisten System-Tasks laufen nur auf dem Cluster-Master.
- **Official REI3 Repository**: Quelle der Standardmodule (`lsw_*`); installiert wird im Admin-Bereich der Oberfläche.
- **Customizing**: Modul mit Eltern-Modul (`parentId`), z. B. `lsw_asset_it` ← `lsw_asset`.
- **Transferdatei**: signierter Original-Stand eines Moduls beim letzten Import (`data/transfer/<modul-id>.json`).
- **Login-ID**: numerische ID eines Benutzerkontos; in Logmeldungen ohne Namen.
- **Builder**: Entwicklungsoberfläche für Module, nur im Wartungsmodus.
"""},
    # Sources (doc chapters): help/en_us_admin.html #general-administration #maintenance-mode #builder-mode
    "betriebszustaende": {"title": "Wartung, Builder, Lizenz, Knoten", "text": """\
- **Wartungsmodus** (`maintenanceMode`, intern `productionMode=0`, Schalter in Admin › System): beim Einschalten werden alle Nicht-Admins abgemeldet, danach können sich nur Admins anmelden (`login_auth.go`). Normal, solange an der Instanz gearbeitet wird; auf Entwicklungsinstanzen häufig Dauerzustand. Keine Empfehlung zum Abschalten.
- **Builder-Modus** (`builderMode`, Admin › System): Module werden bearbeitet; setzt den Wartungsmodus voraus. Signal „hier wird gerade entwickelt“; Änderungen am Modell sind dann zu erwarten.
- **Lizenz**: `licenseUsed=false` → keine Lizenz hinterlegt, Logins unbegrenzt, `licenseActive=false` ist normal. `licenseUsed=true` und abgelaufen → Logins werden gesperrt (`login_session.go`). Eine aktive Lizenz brauchen u. a. LDAP-Import (`ldap_import.go`) und OAuth bei Mail-Konten (`mail_receive.go`).
- **Knoten**: `letzterCheckIn` wird vom System-Task `clusterCheckIn` alle 60 s geschrieben. Liegt er mehrere Minuten zurück, läuft der Knoten nicht oder hängt. `gestartet` = Start des Prozesses; ein Neustart setzt die Zählung nie gelaufener System-Tasks neu.
- **Versionsfreigabe** (REImdall): `freigegeben` = getestet; `warnung` = neuerer Minor-Stand als getestet, Werkzeuge laufen; `gesperrt` = unbekanntes Feature-Release, nur `status_abrufen` läuft.
"""},
    "zeitplaene": {"title": "Zeitpläne von Backend-Funktionen", "text": """\
- **Einrichten** (Builder-Modus): Builder › Funktionen (back) › Funktion öffnen › Zeile „Zeitpläne“ › Hinzufügen; je Zeitplan „Einmalig“ oder „Regelmäßig“, dann „Alle <Wert> <Einheit>“, ab Tagen mit Uhrzeit, bei Wochen/Monaten/Jahren mit Tag; dann speichern (`www/comps/builder/builderPgFunction.js 14-60, 617-636`). Nicht bei Trigger- und Benutzer-Sync-Funktionen. Kontrolle und „Sofortige Ausführung planen“: Admin › Zeitpläne, Tabelle „Aufgaben von Anwendungen“ (`www/comps/admin/adminScheduler.js 140-170`).
- Modul-Zeitpläne laufen **nur auf dem Cluster-Master**; Zustand global in `instance.schedule` (`date_attempt`, `date_success`).
- Intervalle: `seconds`, `minutes`, `hours` (ab letztem Versuch), `days`, `weeks`, `months`, `years` (mit Uhrzeit `at_hour`/`at_minute`, bei Wochen/Monaten auch `at_day`), `once`.
- **`once` (einmalig)**: läuft, solange `date_attempt = 0`. Danach lädt der Scheduler den Zeitplan nicht mehr (`scheduler.go`: Bedingung `date_attempt = 0 OR interval_type <> 'once'`). Ein gescheiterter Versuch zählt ebenfalls. **Kein automatischer Neuversuch – weder durch Neustart noch durch Knotenstart.** Erneut ausführen: Ursache beheben, dann als Admin den Zeitplan manuell ausführen (intern `instance_cluster.run_task`). Einmalige Funktionen dienen oft der Einrichtung oder Migration nach einem Import.
- **Befunde in REImdall**: `scheitert` = letzter Versuch nach letztem Erfolg; `ueberfaellig` = letzter Erfolg älter als Intervall × Toleranz; `nie_gelaufen` = noch kein Versuch, obwohl fällig.
- **Fehler** stehen im Log-Kontext `scheduler`: `task '<funktionsname>' failed to execute, <PostgreSQL-Fehler>` – Funktionsname ohne Modul, **ohne** CONTEXT-Zeile. Für die Zeile: `funktion_zeigen` und den Fehler im Code suchen.
- Scheduler-Fehler laufen nicht durch die Fehlerumwandlung der Oberfläche: auch „erwartete“ Fehler (23505, 23503, 23502, R3_MSG) erscheinen hier im Log.
- **Parallel, je eigene Transaktion**: alle fälligen Zeitpläne startet der Scheduler gleichzeitig (je eine Goroutine, `scheduler.go`), jede Funktion läuft in eigener Transaktion (`spooler.go`: Begin → Funktion → Commit). Es gibt keinen gemeinsamen Commit einer „Runde“; scheitert eine Funktion, rollt nur sie zurück. Nach einem Import starten mehrere Einmal-Funktionen in derselben Sekunde – greifen sie auf dieselben Zeilen zu (z. B. Prüfen per SELECT, dann INSERT), kann eine an einem Unique-Index scheitern. Jede gescheiterte Funktion hat ihren eigenen Grund; bei Funktionen, die andere aufrufen, den Aufrufweg mit funktion_zeigen verfolgen.
- Ein Zeitplan ruft die Funktion **ohne Argumente** auf. Argumente ohne `DEFAULT` führen zu `42883 function … does not exist`.
"""},
    "systemtasks": {"title": "System-Tasks von REI3", "text": """\
Name (Intervall, wo) – Aufgabe. Im Log erscheinen sie mit dem englischen Namen in Klammern.
- adminMails (1 Tag, Master) – Hinweismails an Admins („Admin notification mails“)
- backupRun (1 h, Master) – integrierte Sicherung, nur wenn Sicherungen konfiguriert sind („Integrated full backups“)
- cleanupBruteforce (1 Tag, je Knoten) – Sperrliste für Anmeldeversuche leeren
- cleanupDataLogs (1 Tag, Master) – alte Änderungsprotokolle löschen
- cleanupFiles (1 Tag, Master) – nicht mehr referenzierte Dateien löschen
- cleanupLogs (1 Tag, Master) – System-Log älter als `logsKeepDays` löschen („Cleanup of system logs“)
- cleanupTempDir (1 Tag, Master) – Temp-Verzeichnis leeren
- clusterCheckIn (60 s, je Knoten, nicht abschaltbar) – Lebenszeichen des Knotens
- clusterProcessEvents (5 s, je Knoten) – Cluster-Ereignisse verarbeiten („Cluster event processing“)
- codesGenerate (15 s, Master) – QR-/Barcodes aus `code_spool`
- dbOptimize (≈ 30 Tage, Master) – Datenbankpflege
- dbSync (15 s, Master) – Datenbank-Synchronisation
- docsGenerate (15 s, Master) – Dokumente/PDF aus `doc_spool`
- filesProcess (10 s, Master) – Datei-Spool (Export, Import, Text lesen/schreiben)
- httpCertRenew (1 Tag, je Knoten) – erneuertes HTTPS-Zertifikat laden
- importLdapLogins (15 min, Master) – LDAP-Import (Lizenz nötig)
- mailAttach (30 s, Master) – Anhänge eingegangener Mails an Datensätze hängen
- mailRetrieve (60 s, Master) – Mails abholen
- mailSend (10 s, Master) – Mails versenden
- repoCheck (1 Tag, Master) – Updates im Official REI3 Repository prüfen
- restExecute (15 s, Master) – REST-Aufrufe aus `rest_spool`
- systemMsgMaintenance (30 s, Master) – Wartungsmodus nach Systemnachricht setzen
- updateCheck (1 Tag, Master) – neue REI3-Version prüfen; läuft beim ersten Start sofort
Admins können Intervall und Aktivierung ändern (Admin → Zeitpläne); clusterCheckIn, clusterProcessEvents und systemMsgMaintenance sind nicht abschaltbar. Ein nie gelaufener System-Task zählt ab Start des Knotens; tägliche Tasks laufen also frühestens 24 h nach einem Neustart.
"""},
    "logs": {"title": "REI3-Log lesen", "text": """\
- Kontexte: api, backup, cache, cluster, code, csv, dbSync, doc, file, imager, ldap, mail, module, oauth, scheduler, server, transfer, websocket. Level 1 = Fehler, 2 = Warnung, 3 = Info. Standard je Kontext ist 2; Info-Einträge erscheinen nur, wenn der Admin das Level erhöht hat. Die aktuellen Level zeigt `einstellungen_zeigen` (bereich log).
- Aufbewahrung `logsKeepDays` (Standard 90), danach löscht `cleanupLogs`.
- **Erwartete Fehler** werden bei Benutzeraktionen **nicht** geloggt, der Anwender sieht eine Meldung: `23502` NOT NULL, `23503` mit `fk_…`, `23505` mit `ind_…` oder Login-Name, `22P02` ungültige Eingabe, `P0001` mit `R3_MSG` (aus `instance.abort_show_message`), `0A000` geänderter Plan-Cache (`handler_error.go`).
- **Websocket-Level 3 (Info)** schreibt jede Anfrage einer Sitzung mit vollständigen Nutzdaten ins Log: `TRANSACTION n, <aktion> <ressource>, payload: …` (`request.go` 54) – Datensatzwerte, Builder-Code und **Passwörter im Klartext** (Benutzer anlegen, Passwort ändern, Mail-/DB-Sync-Konten). Nur kurz einschalten und zurücksetzen. REImdall maskiert Passwortfelder immer und blendet die Nutzdaten im `private_mode` (Standard) aus.
- **Unerwartete Fehler** einer Benutzeraktion: `websocket`, Warnung, `TRANSACTION n failure (login ID x), <Fehler>`; bei PostgreSQL-Fehlern folgt `CONTEXT:` mit Funktion und Zeile (kann leer sein).
- **Ladefehler**: zusätzlich `, SQL: …` mit dem erzeugten SQL einer Liste/eines Formulars – Ursache meist die Konfiguration (Spalten, Gruppierung, Filter), nicht Backend-Code.
- **Modul-Logs** (`instance.log_info/_warning/_error`, Kontext `module`): laufen in der Transaktion des Aufrufers – scheitert diese danach, verschwindet auch der Log-Eintrag. Ausgegeben nur, wenn das Level des Kontexts `module` reicht.
- **Zeitplan-Fehler**: `scheduler`, siehe Thema zeitplaene.
- Meldungen werden auf 10 000 Zeichen gekürzt. REImdall kürzt zusätzlich Query-Strings in URLs und das letzte Glied von IP-Adressen.
- Viele Info-Einträge im Kontext `api` (`is called with`, `is calling`) sind normaler REST-Verkehr.
"""},
    "fehlercodes": {"title": "Häufige PostgreSQL-Fehler (SQLSTATE)", "text": """\
- 23505 unique_violation – doppelter Wert; Index mit objekt_aufloesen auflösen.
- 23503 foreign_key_violation – Verweis auf fehlenden Datensatz oder Löschen eines referenzierten.
- 23502 not_null_violation – Pflichtattribut leer.
- 22P02 invalid_text_representation – Text lässt sich nicht in den Zieltyp wandeln (z. B. Zahl/UUID).
- 22012 division_by_zero.
- P0001 raise_exception – `RAISE EXCEPTION`; mit `R3_MSG` gewollte Meldung an den Anwender.
- 42883 undefined_function – Funktion mit diesen Argumenttypen fehlt; bei Zeitplänen meist Argumente ohne `DEFAULT`.
- 42703 undefined_column, 42P01 undefined_table – Spalte/Tabelle fehlt (Modell geändert, Code nicht).
- 42803 grouping_error – Spalte fehlt im `GROUP BY` (häufig Listen mit Aggregation).
- 42601 syntax_error – Syntaxfehler im SQL/PL/pgSQL.
- 42501 insufficient_privilege – fehlende Rechte.
- 25006 read_only_sql_transaction – Schreibversuch in lesender Transaktion.
- 40001 / 40P01 – Serialisierungsfehler / Deadlock; meist parallele Zugriffe, Wiederholung hilft.
- 57014 query_canceled – Zeitlimit überschritten (`dbTimeoutDataWs` 300 s, `dbTimeoutDataRest` 60 s).
- 57P01 admin_shutdown – Verbindung vom Server beendet, typisch bei PostgreSQL-Neustart; einmalig harmlos.
- 53300 too_many_connections.
- 0A000 – zwischengespeicherter Plan nach Schemaänderung; REI3 behandelt das als erwartet.
- **Keine Datensatzsperre**: REI3 sperrt beim Öffnen oder Bearbeiten nichts und warnt nicht vor paralleler Bearbeitung; es gibt keine Meldung „Datensatz gesperrt“. Sperren sind nur die Zeilensperren von PostgreSQL innerhalb einer Transaktion (Wartezeit, 40P01 Deadlock, 57014 Zeitlimit). Eine andere Sperrmeldung stammt aus Modulcode (verwendung text=…).
"""},
    "spools": {"title": "Warteschlangen (Spools)", "text": """\
- **mail_spool** (ausgehend: Task mailSend, 10 s; eingehend: mailRetrieve/mailAttach): Ausgehende Mails werden je Mail-Konto bis zur eingestellten Wiederholungszahl im eingestellten Abstand erneut versucht, dazu gilt ein Sendelimit je Zeitraum. Fehler: `mail`, „is unable to send (attempt n)“. Viele Einträge mit hoher Versuchszahl = Versand scheitert dauerhaft (Konto, Server, Empfänger).
- **rest_spool** (Task restExecute, 15 s): höchstens **5 Versuche**, danach bleibt der Eintrag liegen und wird nicht mehr versucht. Nach Erfolg wird er gelöscht und ggf. die Callback-Funktion aufgerufen. Fehler: `api`, „failed to execute REST call …“.
- **file_spool** (Task filesProcess, 10 s): Einträge werden **immer gelöscht, auch bei Fehler**; Fehler nur im Log (`file`, „failed to execute task“). Hängende Einträge sind daher ungewöhnlich.
- **doc_spool** (docsGenerate) und **code_spool** (codesGenerate): **ein Versuch**; bei Fehler wird der Auftrag gelöscht, neu erzeugen nötig. Fehler: `doc` „unable to generate document“, `code` „unable to generate code“.
- **DB-Sync send_spool** (dbSync): Fehler im Kontext `dbSync`.
- REImdall zeigt nur Anzahl, Alter und Versuche – keine Inhalte (Empfänger, URLs, Header sind Tabu).
"""},
    "backend_api": {"title": "REI3-Funktionen für Backend-Code (instance.*)", "text": """\
- Meldung an den Anwender: `instance.abort_show_message(text)` (bricht ab, erwarteter Fehler R3_MSG).
- Log: `instance.log_info/_warning/_error(text, app_name)`, `instance.log(level, text, app_name)` – in der Transaktion des Aufrufers.
- Benutzer: `get_login_id()`, `get_user_id()`, `get_name()`, `get_language_code()`, `get_login_language_code()`, `has_role(login, rolle, vererbt)`, `has_role_any`, `get_role_ids`, `user_meta_set`, `user_sync`, `user_sync_all`.
- Mail: `mail_send(betreff, text, an, cc, bcc, konto, datensatz, attribut)` → `mail_spool`; `mail_get_next(konto)`, `mail_delete`, `mail_delete_after_attach`.
- REST: `rest_call(methode, url, body, headers, tls_skip, callback, callback_wert)` → `rest_spool`, Antwort über Callback-Funktion.
- Dateien: `file_create(_text)`, `file_export(file_id, pfad, version, überschreiben)`, `file_export_text(pfad, text, überschreiben)`, `file_import(pfad, attribut, datensatz)`, `file_import_text(pfad, funktion)`, `file_text_read(_cb)`, `file_link/_unlink`, `files_get` – alle über `file_spool`, asynchron.
- Dokumente/Codes: `pdf_create_attach`, `pdf_create_export`, `qrcode_generate`, `barcode_generate` – asynchron über Spools.
- Sonstiges: `get_public_hostname()`, `get_preset_record_id(preset)`, `update_collection`, `instance_cluster.run_task(task, funktion, zeitplan)`.
- Asynchrone Funktionen liefern nur „eingereiht“; Fehler erscheinen später im Log des jeweiligen Kontexts.
"""},
    # Sources: help/en_us_builder.html #data-storage #relations #attributes #relationships #presets #indexing
    # #triggers #change-logs; langs/de_de builder.relation.*; pgTrigger.go; types_schema.go
    "elemente_daten": {"title": "Anwendungselemente: Daten (Builder)", "text": """\
Im Builder je Anwendung definiert (Builder › Relationen), gespeichert in `app.*`, angelegt im Schema des Moduls. REImdall zeigt es mit `relation_zeigen`.
- **Relation** (`app.relation`) → Tabelle; Name intern, Titel übersetzt. Optionen: Datensatztitel, E2E-Verschlüsselung (nur beim Anlegen), Änderungshistorie.
- **Attribut** (`app.attribute`) → Spalte. Wertetypen u. a. Text (ein-/mehrzeilig, formatiert), Zahl (ganz, dezimal, Gleitkomma), Farbe, Dateien, Ja/Nein, Barcode/QR, Zeichnung, Datum+Zeit/Datum/Zeit (als Unix-Zeit gespeichert, s. Thema datum_und_zeit), UUID, Textsuch-Wörterbuch, Beziehung. „Muss Wert haben“ = NOT NULL, Standardwert = DEFAULT. Jede Relation hat das Attribut `id` (Primärschlüssel, fortlaufende Zahl).
- **Beziehung**: Attribut `n:1` oder `1:1` mit Fremdschlüssel `fk_<attribut-id>`; n:m über eine dritte Relation mit zwei n:1-Attributen. ON DELETE/UPDATE: NO ACTION/RESTRICT (blockieren, 23503), CASCADE (abhängige löschen), SET NULL, SET DEFAULT.
- **Index** (UI „Indexe“, `app.pg_index`) → `ind_<index-id>`; Einzigartig verhindert Duplikate (23505) und dient als Datensatzerkennung für CSV-Import und API. Textindex (GIN) für Volltextsuche, optional mit Wörterbuch-Attribut. Beziehungs- und Primärschlüssel-Indexe legt REI3 selbst an.
- **Preset** (UI „Vordefinierte Datensätze“, `app.preset`): Datensatz, den REI3 beim Import anlegt. „Geschützt“ (Datensatz) verhindert Löschen, geschützte Werte verhindern Ändern; nur Geschütztes wird bei Updates nachgezogen, gelöschte/geänderte ungeschützte Presets bleiben so. Wird ein Preset im Modul gelöscht, löscht der Import auch den Datensatz. Werte: `relation_zeigen vorgabe=<name>` (gekürzt; Geheimnisse und verschlüsselte Attribute nie). **Datensatztitel** (`relation_record_title`): Attribute, die Beziehungsfelder und der Formularkopf für einen Datensatz zeigen.
- **Trigger** (`app.pg_trigger`) → `trg_<id>`: Backend-Funktion vom Typ trigger, BEFORE/AFTER, INSERT/UPDATE/DELETE, EACH ROW oder je Anweisung, Kondition, DEFERRED (erst beim Commit). Läuft für jeden Schreibenden – Oberfläche, API, Funktion, Zeitplan, Import; auch Trigger anderer Module auf derselben Relation.
- **Änderungshistorie** (`retention_count/_days`): „X Änderungen behalten“ und „Für X Tage behalten“; es gilt die großzügigere Regel, der System-Task cleanupDataLogs löscht den Rest. Ohne Einstellung keine Historie.
"""},
    # Sources: help/en_us_builder.html #date-and-time-management
    "datum_und_zeit": {"title": "Datum und Zeit in REI3-Daten", "text": """\
- Alle Datums- und Zeitwerte stehen als **Unix-Zeit** (Sekunden seit 1970-01-01 00:00 UTC) in integer/bigint-Spalten, nicht als PostgreSQL-`timestamp`.
- **Datum**: Mitternacht UTC des Tages, ohne Zeitzone (2017-08-02 → 1501632000).
- **Zeit**: Sekunden seit Mitternacht (0–86399), ohne Zeitzone.
- **Datum+Zeit**: echter Zeitpunkt; der Browser rechnet beim Eingeben und Anzeigen die lokale Zeitzone um, die Zeitzone der Eingabe wird nicht gespeichert.
- Die drei Typen sind nur untereinander vergleichbar; ein Datum als Datum+Zeit anzuzeigen ergibt je nach Zeitzone einen falschen Tag. Gemischt sind sie nur in Datumsbereichen und Kalendern erlaubt.
- Preset-Werte für Datum/Zeit ebenfalls als Unix-Zeit angeben.
- REImdall-Ausgaben dagegen zeigen Zeiten in Ortszeit des REI3-Hosts (Feld `zeitzone`).
"""},
    # Sources: help/en_us_admin.html #authentication-and-authorization; help/en_us_builder.html
    # #roles-and-access-management #policies #user-sync #end-to-end-encryption; data/data.go 76-124; langs/de_de
    "rollen_und_zugriff": {"title": "Benutzer, Rollen, Richtlinien, Verschlüsselung", "text": """\
- **Anmeldung**: lokal (Admin › Benutzer), OAuth2/OpenID Connect (Admin › OAuth-Clients), LDAP mit regelmäßigem Import und Live-Passwortprüfung (Admin › LDAP-Verbindungen), öffentlich über feste URL. MFA per TOTP für lokale und LDAP-Benutzer; Admins können MFA zurücksetzen und erzwingen. Jeder Benutzer hat einen eindeutigen Namen.
- **Rollen** definiert der Modulautor im Builder (Builder › Rollen), zugewiesen werden sie vom Admin (Admin › Mitgliedschaften oder beim Benutzer) oder per Rollen-Mapping aus OAuth-Claims bzw. LDAP-Gruppen. Rechte sind kumulativ, es gibt kein „Verbieten“. Rollen steuern Datenzugriff (Lesen/Schreiben/Löschen je Relation und Attribut), Menüs, Sammlungen, Suchleisten, Widgets, APIs, Client-Ereignisse, Startformular. Rollen können Mitglied anderer Rollen sein (Vererbung, auch über Anwendungen hinweg); „Zuweisbar“ = im Admin direkt zuweisbar. Die Rolle „everyone“ gilt für alle Benutzer.
- **Richtlinien** (engl. Policies, UI „Richtlinien“ an der Relation): je Rolle und Handlung (Auswählen/Verändern/Löschen) eine Filterfunktion „Datensatz-IDs erlauben“ oder „… blockieren“ (Backend-Funktion, liefert ID-Array). Es gilt die erste passende Richtlinie in der Reihenfolge; passt keine, voller Zugriff. Wirkt nur bei Zugriff über Oberfläche und API; Backend-Funktionen, Trigger und Zeitpläne umgehen sie. Filter in Formularen/Listen sind dagegen kein Schutz (Browser-Code).
- **Attribut für Rollen ausblenden**: zwei Schritte. Schutz: im Builder der Rolle am Attribut kein Leserecht geben; das Recht am Attribut geht dem der Relation vor. Über alle Rollen des Benutzers gilt aber das höchste. Eine Abfrage mit einem Attribut ohne Leserecht scheitert ganz („unauthorized“, `data/data_get.go 269-280`), das Feld verschwindet nicht von selbst. Deshalb zusätzlich das Feld standardmäßig auf „versteckt“ setzen und mit einer Zustandsregel (Bedingung „Rolle“) einblenden. Die Zustandsregel allein ist kein Schutz. Prüfen: rollenmatrix (Attribute), formular_zeigen teil=zustaende.
- **Benutzer abmelden**: einen Knopf für alle gibt es nicht. Alle Nicht-Admins: Wartungsmodus einschalten (danach wieder aus); eine Person: Benutzer unter Admin › Benutzer deaktivieren.
- **Zwei-Faktor-Anmeldung (MFA, TOTP-App)**: jeder Benutzer selbst in seinen Einstellungen („Multi-Faktor-Authentifizierung hinzufügen“, QR-Code); erzwingen für alle unter Admin › System (`mfaRequired`), abweichend je Benutzer in Admin › Benutzer, dort auch zurücksetzen. Gilt nicht für die Anmeldung über OAuth.
- **Fehlgeschlagene Anmeldungen**: `log_suche text="failed to authenticate" level=2`, über die API `text="aborted"`; keine Treffer = keine im Log (Stufe des Kontexts websocket muss mindestens Warnungen erfassen). Die Zähler des Bruteforce-Schutzes liegen nur im Speicher.
- **Wer ist oder war angemeldet**: Admin › Benutzersitzungen (offene Sitzungen mit Beginn, Gerät, Adresse). REImdall zeigt keine Benutzerkonten und keine Anmeldezeiten; das Log nennt höchstens Login-IDs. Welche LDAP-Verbindungen, OAuth-Clients und Mail-Konten eingerichtet sind: `einstellungen_zeigen bereich=verbindungen` (ohne Zugangsdaten); Fehler im Log (Kontexte ldap, oauth, mail).
- **Benutzer-Sync-Funktion** (Builder › Anwendung): Backend-Funktion, die REI3 bei jeder Änderung oder Löschung eines Benutzers aufruft (auch beim LDAP-Import), um eine eigene Benutzer-Relation zu pflegen.
- **E2E-Verschlüsselung**: je Relation beim Anlegen, dann je Attribut. Verschlüsselt im Browser für berechtigte Benutzer; Server, Admins und REImdall sehen nur Chiffrat. Benutzer müssen die Verschlüsselung einmal in den persönlichen Einstellungen einrichten. Kein Filtern/Sortieren auf verschlüsselten Werten; verliert jeder Berechtigte den Zugang, sind die Daten verloren.
"""},
    # Sources: help/en_us_builder.html #functions #frontend-functions #backend-functions #troubleshooting
    "funktionen": {"title": "Frontend- und Backend-Funktionen", "text": """\
- **Frontend-Funktion** (Builder › Funktionen (front), `app.js_function`): JavaScript im Browser; global für die Anwendung oder an ein Formular gebunden (dann Zugriff auf dessen Felder). Ausgelöst durch Formular öffnen/speichern/löschen, Feldänderung, Button, Formularaktion, Client-Ereignis, Sitzungsstart. Fehler erscheinen **nie** im Server-Log.
- **Backend-Funktion** (Builder › Funktionen (back), `app.pg_function`): PL/pgSQL in PostgreSQL. Aufgerufen durch Trigger, Zeitplan, andere Funktionen, Frontend-Funktionen (wenn dafür freigegeben), Richtlinien-Filter, Spaltenwerte, Benutzer-Sync, Client-Ereignisse. `funktion_zeigen` zeigt den laufenden Code.
- **Platzhalter** im Code verweisen auf Relationen, Attribute und Funktionen; REI3 setzt beim Speichern die echten Namen ein. Umbenennen ist dadurch sicher, Löschen eines verwendeten Elements blockiert der Builder.
- **Instanz-Funktionen**: im Backend `instance.*` (Mail, REST, Dateien, Log, Benutzer; s. Thema backend_api), im Frontend `app.*` (Navigation, Rollenprüfung, Backend-Funktion aufrufen, PDF aus HTML). Jede Funktion hat im Builder eine Kontexthilfe.
- Der Builder prüft nur die Syntax; Logikfehler zeigen sich erst zur Laufzeit (Log-Kontexte websocket, scheduler).
"""},
    # Sources: help/en_us_builder.html #presentation-and-user-interfaces #forms (incl. h3) #help-articles
    # #translations #icons #menus #variables #widgets #optimizing-for-mobile-devices; langs/de_de builder.*;
    # www/comps/kanban.js 181 + 510 + 755-799 (drag writes axis + sort attribute, needs U on join 0 and open form);
    # www/comps/calendar.js 602 + gantt.js 900 (read only); handler/ics_download/ics_download.go 62-78 + 111-128
    # (fixed token, login rights, base filters only, icsDaysPre/Post);
    # request/request_clientEvent.go 71-94 (client event: arguments from the fat client passed to the function); www/comps/chart.js 159-177 (dataset = visible columns);
    # www/comps/form.js 749-758 + shared/generic.js 51-60 (effect data options)
    "elemente_oberflaeche": {"title": "Anwendungselemente: Oberfläche (Builder)", "text": """\
Läuft im Browser; `formular_zeigen` zeigt Felder, Zustände, Auslöser und Schreibwege. Datenzugriff über Abfragen (Thema abfragen).
- **Formular** (Builder › Formulare, `app.form`): Datenformular (mit Abfrage, bearbeitet den Datensatz der Basisrelation und verbundener Relationen) oder Formular ohne Daten (Übersicht, Dashboard). Felder: Container (Layout nach CSS-Flexbox), Reiter, Datenfelder (Attribute, auch Beziehungen n:1/n:m), Datenanzeige-Felder (Liste, Kalender, Gantt, Kanban, Diagramm), Beschriftung, Button, Variable. Optionen u. a. „Keine Datenaktionen“, Preset beim Öffnen.
- **Spezialfelder**: **Kalender/Gantt** lesen nur; Beginn/Ende sind Datumsattribute an einem Relationsindex der Abfrage (falscher Index → leer). **ICS**: Abruf per fester Token-URL ohne Anmeldung, mit den Rechten des Token-Besitzers, nur Basisfilter (keine Feld-/Variablenfilter), Zeitraum begrenzt durch `icsDaysPre/Post`. **Kanban** schreibt beim Ziehen Achsen- und Sortierattribut der Kartenrelation (braucht U auf Index 0 und ein Öffnen-Formular) – Trigger und Rechte wie beim Speichern. **Diagramm**: ECharts-Optionen; `encode` zählt die sichtbaren Spalten ab 0, ein Index darüber ergibt eine leere Serie ohne Logeintrag.
- **Feldzustand**: versteckt, Standard (Pflicht bei NOT NULL, nur lesen ohne Schreibrecht), optional, nur lesen, Pflicht.
- **Formularzustände**: Bedingungen (Feldwert, Rolle, Sammlung, Variable, neuer Datensatz …) → Effekte auf Felder, Aktionen, Reiter; bei Konflikt gilt der letzte Zustand. Ein Effekt kann auch Datenaktionen (anlegen/ändern/löschen) des Formulars oder eines Datenfelds einschränken – nur in der Oberfläche, Rechte im Server bleiben.
- **Formularaktionen**: Buttons in der Aktionsleiste (Frontend-Funktion, Formular öffnen, PDF).
- **Menüs** (Builder › Menüs): Hauptmenü oben aus allen zugänglichen Anwendungen (2 Ebenen, Reihenfolge per Standardposition, im Admin änderbar); Anwendungsmenü links mit Einträgen, Untereinträgen und Menü-Reitern; Sichtbarkeit je Rolle.
- **Variablen**: global (je Browser-Sitzung) oder formulargebunden; Start NULL.
- **Widgets**: kleine Formulare oder Sammlungen für die Startseite der Benutzer, sichtbar je Rolle. **Einstiege** eines Formulars außer Menüs: Startformular des Moduls oder je Rolle, Widget, Anmeldeformular (Builder › Anmeldeformulare: verknüpft einen Login mit einem Datensatz, ausgewählt in Admin › Benutzer; alle der Instanz nennt `modul_karte` ohne modul), Öffnen aus anderen Formularen – `formular_zeigen` nennt sie unter `erreichbarUeber`.
- **Client-Ereignisse** (nur Fat Client): Verbindung, Trennung oder Tastenkürzel rufen eine Frontend- oder Backend-Funktion mit den gewählten Argumenten (Zwischenablage, Hostname, Benutzername, Fenstertitel) in dieser Reihenfolge auf.
- **Hilfe-Artikel**: Anwendungshilfe und Formular-Kontexthilfe (Fragezeichen-Button), auch als PDF.
- **Übersetzungen**: je 5-stelligem Sprach-Code (de_de, en_us …) für Titel von Anwendung, Attributen, Rollen, Formularen, Feldern, Spalten, Menüs, Hilfen; fehlt eine, gilt die Rückfallsprache. Admins können Bezeichnungen je Instanz überschreiben (Admin › Übersetzungen).
- **Icons**: PNG bis 64 KB, quadratisch.
- **Mobil**: Spalten und Felder lassen sich für mobile Geräte ausblenden.
"""},
    # Sources: help/en_us_builder.html #queries #columns #collections #search-bars
    # #data-display-fields-not-showing-expected-records #application-causes-sql-errors; langs/de_de builder.query.*;
    # www/comps/list.js 845 + form.js 819-839 + shared/form.js 74-83 (choice filters, first choice default, last choice per user/field);
    # langs/de_de 1914-1916 (Filtersätze, selectable from 2);
    # handler/csv_upload/csv_upload.go 173-227 (one tx, user rights, abort on first failing line); www/comps/list.js 812-816 (bulk needs U on index 0)
    "abfragen": {"title": "Abfragen, Spalten, Sammlungen, Suchleisten", "text": """\
- **Abfrage** (`app.query*`): Basisrelation (Index 0) plus über Beziehungsattribute verbundene Relationen (Join F/I/L/R, je eigener Index; dieselbe Relation kann mehrfach vorkommen). Je Relation C/U/D = darf anlegen/ändern/löschen; ohne U sind ihre Felder nur lesbar. Sortierung, Ergebnislimit, „Datensatzerkennung“ (Unique-Index) für CSV-Import und API. Genutzt von Formularen, Datenanzeige-Feldern, Sammlungen, APIs, Variablen, Suchleisten, PDFs.
- **Filter**: Filterzeilen mit UND/ODER, Klammern, Operator und zwei Kriterien (Attributwert, Sammlung, Preset-ID, Unterabfrage, fester Wert, Variable, Formularfeld, JavaScript-Ausdruck, Benutzer-ID, Rolle, Sprache, aktuelles Datum ± Versatz). **Filtersätze** (`query_choice`) sind wählbare benannte Filter: Filter eines Filtersatzes gelten nur, wenn er aktiv ist, Filter ohne Filtersatz immer. Aktiv ist zuerst der erste; wählbar erst ab zwei Filtersätzen. REI3 merkt sich je Benutzer und Feld die letzte Wahl – ein Benutzer sieht also womöglich nicht den ersten. `abfrage_zeigen` markiert `[Filtersatz …]`.
- **Spalten**: Attributspalte oder Unterabfrage; Optionen Größe, Länge, Umbruch, Anzeige, Distinct, **Gruppieren**, **Aggregieren** (inkl. „single record“ = erster Treffer). Gruppieren/Aggregieren verlangt, dass alle anderen Spalten ebenfalls gruppiert oder aggregiert sind – sonst 42803. Spalten-Stapel fassen Spalten optisch zusammen (nicht für CSV).
- **Schreiben aus Listen**: **CSV-Import** schreibt alle Zeilen in einer Transaktion mit den Rechten des Benutzers; die erste fehlerhafte Zeile bricht alles ab. Je Join wie API-POST (`api_ablauf`: C/U, Datensatzerkennung). **Massenbearbeitung** ändert alle gewählten Datensätze über ein eigenes Formular (nur mit U auf Index 0). `formular_zeigen` zeigt die Wege unter `schreibt`, Trigger `aufrufweg von=formular:…`.
- **SQL-Vorschau** im Builder zeigt das erzeugte SQL eines Datenanzeige-Felds; erster Schritt bei Ladefehlern (`ladefehler_sql`) und unerwarteten Ergebnissen.
- **Sammlung** (Builder › Sammlungen, `app.collection`): Abfrageergebnis, das beim Login je Benutzer geladen wird; Verwendung als Filter, Standardwert, Bedingung, Zähler in Titelzeile oder Menü. Veraltet bis zur Aktualisierung (Seite neu laden, Funktion, `instance.update_collection`).
- **Suchleiste** (Builder › Suchleisten): eigene Abfrage für die globale Suche, Filter „Benutzereingabe“, nur sichtbar mit Rollenzuweisung. Große Texte brauchen einen Textindex und den Operator `@@`.
- **Volltextsuche** (`data/data_get.go` 675–738, 959–971): Textindex (GIN) auf **einem** Textattribut, Filter mit Operator „enthält (Volltextsuche)“ (`@@`). Links `to_tsvector`, rechts `websearch_to_tsquery`: `a b` = beide, `a or b`, `-a` = ohne, `"a b"` = Wortfolge; nur ganze Wörter, keine Wortteile. Sprache je Datensatz über das Wörterbuch-Attribut des Index, sonst `simple` (ohne Wortstämme). Indexe eines Moduls: `modul_karte teil=relationen` (GIN).
"""},
    # Sources: help/en_us_builder.html #apis #calling-apis #pdf-generation (+h2) #working-with-emails (+h2)
    # #csv-import-and-export #client-events
    "schnittstellen": {"title": "APIs, REST, Mail, PDF, CSV, Client", "text": """\
- **API** (Builder › APIs): REST-Endpunkt auf eine Abfrage. **Freigeben**: API mit Abfrage und Spalten anlegen, GET/POST/DELETE aktivieren, unter Builder › Rollen einer Rolle den Zugriff geben, die Rolle einem eigenen Benutzer ohne MFA zuweisen; vorhandene APIs: `modul_karte teil=apis`. `POST /api/auth` liefert ein Token (Bearer), dann `GET/POST/DELETE /api/<anwendung>/<api>/v<version>[/<id>]`. Gleiche Rollen und Richtlinien wie Benutzer; Trigger laufen wie bei Formularen. Ändern/Zuordnen braucht eine Datensatzerkennung (Unique-Index); Unterabfragen nur bei GET. Neue Version = Kopie, alte bleibt nutzbar. Aufrufe als Info im Log-Kontext `api`, Abbrüche als Fehler im Kontext `server` – Ablauf und Fehlerbilder im Thema api_ablauf.
- **REST aufrufen**: im Backend `instance.rest_call` → `rest_spool`, asynchron, Antwort an eine Callback-Funktion; im Frontend normales JavaScript (CORS-Grenzen).
- **E-Mail**: Konten im Admin (Admin › E-Mail-Accounts, SMTP/IMAP; `einstellungen_zeigen bereich=verbindungen`); Versand mit `instance.mail_send` (ohne Konto: beliebiges Konto), Empfang mit `instance.mail_get_next` in einer Schleife, danach `mail_delete` oder `mail_delete_after_attach` – sonst wird dieselbe Mail erneut geliefert. Warteschlange und Verkehr unter Admin › E-Mail-Warteschlange bzw. E-Mail-Verkehr.
- **PDF**: Vorlagen im Builder › PDFs (Seiten, Flow-/Grid-Felder, Abfrage, Zustände), serverseitig über `doc_spool`, auch zeitgesteuert; oder aus HTML im Browser (`app.pdf_create`), nur interaktiv.
- **CSV**: an Listen aktivierbar; Import legt an/ändert nach C/U der Abfrage, erkennt Datensätze über Unique-Indexe. Keine Dateien, keine Unterabfragen, keine Spalten-Stapel.
- **Client-Ereignisse**: die REI3-Client-App (Windows, Linux X11, macOS) löst bei Hotkey oder Verbinden/Trennen eine Frontend- oder Backend-Funktion aus; Hotkeys aktiviert jeder Benutzer selbst.
"""},
    # Sources: help/en_us_builder.html #the-builder #getting-started (+h2) #building-on-applications
    # #extension-scenarios #important-considerations; help/en_us_admin.html #builder-mode; langs/de_de builder.module.*
    "entwicklung": {"title": "Arbeiten mit dem Builder", "text": """\
- Der **Builder** ist das einzige Werkzeug, mit dem Anwendungen (Module) entstehen und geändert werden. Einschalten: Admin › System, erst Wartungsmodus, dann Builder-Modus; danach Builder-Symbol in der Kopfzeile.
- Regeln der Hersteller-Doku: nie auf einer Produktivinstanz entwickeln (eigene Instanz, portable Version oder Kopie der Produktion); fremde Anwendungen nicht direkt ändern – Änderungen gehen beim nächsten Update verloren; Löschen von Relationen/Attributen löscht Daten auch in Zielinstanzen, Umbenennen ist sicher.
- **Anwendung** (Builder › Anwendung): Name (eindeutig, intern), „Baut auf“ (Abhängigkeiten), „Zugeordnet zu“ (Eltern im Hauptmenü), Icon, Farbe, Standardposition, Startformular und „Startformular nach Rolle“ (ohne gültiges Startformular fehlt die Anwendung im Menü), Anwendungssprachen mit Rückfallsprache, Benutzer-Sync- und Sitzungsstart-Funktion. Veröffentlichungsdatum und Versionen setzt der Export.
- **Auf Anwendungen aufbauen** (Customizing): eigene Anwendung mit „Baut auf“ nutzt Relationen, Formulare, Menüs (ganze Struktur kopierbar), Funktionen und Rollen der Eltern-Anwendung und ergänzt eigene. Gute Praxis: „Nur-Daten“-Rollen ohne Menüs zum Erben. Eltern-Anwendung ggf. im Admin ausblenden.
- **Löschungen** in Eltern-Anwendungen blockiert der Builder, wenn ein Kind-Modul in derselben Instanz darauf verweist. In anderen Instanzen blockiert REI3 dann den Import des Eltern-Updates, bis das Kind-Modul angepasst ist.
- Zum Lernen: Anwendungen aus dem Official REI3 Repository installieren und im Builder ansehen.
"""},
    # Sources: help/en_us_admin.html #deployment-models (+h2) #technical-requirements (+h2) #installation (+h2)
    # #first-access-to-rei3 #configuration #ssl-certificates #proxies #configuration-file
    # #preparing-a-new-postgresql-database #cloud-operations; scheduler/scheduler.go 79, 316 (mirror)
    "plattform": {"title": "Plattform: Bereitstellung, Konfiguration, Zugang", "text": """\
- **Bereitstellungsmodelle**: dediziert (REI3 + eigene PostgreSQL-DB, Windows/Linux; Empfehlung für Produktion), eigenständig (Windows Server, integrierte DB, < 150 Benutzer), portable (Windows, integrierte DB, nur Test/Entwicklung), Docker (Compose-Datei für Test/Entwicklung). Wechsel zwischen Modellen ist möglich.
- **Voraussetzungen**: PostgreSQL ab 15, UTF8, REI3-Datenbankbenutzer mit vollen Rechten auf seine Datenbank; optional ImageMagick/Ghostscript (Vorschaubilder) und PostgreSQL-Client-Werkzeuge (integrierte Sicherung). Jeder moderne Browser, auch mobil.
- **Dienst**: Linux `r3 -install`, dann über systemd; startet er nicht, steht der Grund im syslog (Windows: Anwendungslog), nicht im REI3-Log.
- **Erster Zugang**: Port 443, Benutzer und Passwort `admin` – sofort ändern.
- **config.json** neben `r3`, wirksam erst nach Neustart: `db` (Verbindung, connsMin/Max, embedded), `web` (cert/key, listen, port, tlsMinVersion), `paths` (certificates, files, fileExport/fileImport, temp, transfer), `mirror`, `portable`, `cluster.nodeId` (nie von Hand). Enthält das DB-Passwort; REImdall liest sie nicht.
- **mirror=true** (Spiegel einer Produktivinstanz): REI3 schaltet die Tasks mailSend, mailRetrieve, mailAttach, restExecute, dbSync, backupRun und adminMails ab. Mail- und REST-Spools wachsen dann ohne Fehler im Log; REImdall sieht den Schalter nicht.
- **Zertifikate**: HTTPS (`web.cert`/`web.key` in config.json) und S/MIME je Mail-Konto, beide im Verzeichnis certificates. Ablaufdaten zeigt weder REI3 noch REImdall: im Browser am Schloss ansehen. Ohne Dateien erzeugt REI3 ein selbstsigniertes; erneuerte Dateien übernimmt es ohne Neustart. Lässt sich ein Zertifikat nicht laden, startet REI3 nicht.
- **Proxy**: Browser halten eine dauerhafte Websocket-Verbindung; Proxy-Timeouts dafür abschalten oder auf Stunden setzen, sonst Verbindungsabbrüche und verlorene Eingaben. Im Cluster muss ein Client beim selben Knoten bleiben.
- **Internet**: Bruteforce-Schutz (Admin › System) ist eingebaut, reicht allein aber nicht.
"""},
    # Sources: help/en_us_admin.html #backup-and-recovery #database #clustering-and-system-performance;
    # backup/backup.go 36-42, 158-193 (contents), backup_linux.go 6; comps/admin/admin.js (Professional section); langs/de_de admin.backups.*
    "sicherung_cluster": {"title": "Sicherung, Cluster und Leistung", "text": """\
- **Vollständig sichern**: Datenbank, `config.json` und die Verzeichnisse certificates, files und transfer.
- **Integrierte Sicherung**: Admin › Sicherungen („Integrierte Vollsicherungen“): Zielverzeichnis, Täglich / Wöchentlich / Alle 30 Tage, „Versionen behalten“. Jeder Lauf ist eine **vollständige** Sicherung: Datenbank (`pg_dump`, daher PostgreSQL-Client-Werkzeuge nötig) plus certificates, `config.json` (mit DB-Passwort), files und transfer – das Ziel entsprechend schützen. Keine inkrementellen Sicherungen. Ausgeführt vom System-Task backupRun (stündliche Prüfung, Cluster-Master). Log ohne Konfiguration: Info „no backup jobs active“ (nur sichtbar, wenn das Log-Level für backup auf Info steht – fehlende Log-Einträge beweisen also nichts); ohne Verzeichnis: Fehler „backup directory not defined“. Ob gesichert wurde, zeigt die Liste „Sicherungssätze“ auf derselben Seite. Ziel auf einen getrennten Speicherort legen.
- **Manuell**: `pg_dump -Fd` und `pg_restore --no-owner` in eine leere, neue Datenbank. Bei großen Datenmengen inkrementelle Verfahren außerhalb von REI3.
- **Cluster**: alle Knoten nutzen dieselbe Datenbank und dieselben Dateipfade; ein neuer Knoten mit leerer `cluster.nodeId` registriert sich selbst, Cluster-Master und Aufgaben verteilt REI3 automatisch. Übersicht: Admin › Cluster (Abschnitt Professional).
- **Leistung**: REImdall misst keine Laufzeiten einzelner Abfragen; das können nur PostgreSQL-Werkzeuge (`pg_stat_statements`, `log_min_duration_statement`). Hinweise liefern `status_abrufen` (wartende Sperren), `modul_karte teil=relationen` ohne modul (größte Tabellen) und `log_suche text=timeout`. Ursache ist meist nicht REI3 selbst, sondern Datenbanklast, fehlende Indexe (Sache des Modulautors) oder langsamer Speicher. Ein Cluster hilft nur, wenn der REI3-Dienst selbst ausgelastet ist.
"""},
    "anpassungen_instanz": {"title": "Anpassungen durch Admins und Benutzer (ohne Builder)", "text": """\
Gehören zur Instanz, nicht zum Modul; ein Modul-Update überschreibt sie nicht. Gespeichert in `instance.*`.
- **Benutzer** (`instance.login`, Admin-Flag, Sperre), **Rollen-Zuweisung** (`login_role`), **Login-Vorlagen** für Benutzereinstellungen (`login_template`), Benutzer-Metadaten (`login_meta`).
- **Anmeldung von außen**: LDAP-Verbindungen mit Rollen-Zuordnung (`instance.ldap`, Lizenz nötig), OpenID-/OAuth-Clients (`oauth_client`), feste Tokens je Login für Fat-Client, Kalender-Abo (ICS) und TOTP (`login_token_fixed`). Inhalte sind Tabu für REImdall.
- **Mail-Konten** (`instance.mail_account`): SMTP/IMAP, Sendelimits, Wiederholungen; Zugangsdaten Tabu.
- **Übersetzungen überschreiben**: Admins können Bezeichnungen aller Module je Instanz ersetzen (`instance.caption`, Vorrang vor `app.caption`).
- **Erscheinungsbild**: Firmenname, Logo, Farben, Login-Bild, Willkommenstext, eigenes CSS (`config`: company*, css); PWA-Namen/-Icons, PWA-Domains je Modul (`pwa_domain`).
- **Sicherheit**: Passwortregeln (pw*), MFA (mfaRequired), Schutz vor Anmeldeversuchen (bruteforce*), Gültigkeit der Anmeldung (tokenExpiryHours).
- **Betrieb**: Zeitpläne der System-Tasks (Intervall, aktiv), Log-Level je Kontext (log*), Aufbewahrung (logsKeepDays, mailTrafficKeepDays, fileVersionsKeep*, filesKeepDaysDeleted), Sicherungen (backup*), Systemnachricht mit automatischem Wartungsmodus (systemMsg*), Wartungs- und Builder-Modus, Repositories (`instance.repo`), Cluster-Knoten.
- **Benutzer selbst**: persönliche Einstellungen, Favoriten, Startseiten-Widgets, Listen-Spalten/Filter (`login_setting`, `login_favorite`, `login_widget_group`, `login_options`) – personenbezogen.
- **Customizing-Modul**: der vorgesehene Weg, ein fremdes Modul (z. B. `lsw_*`) zu erweitern: eigenes Modul mit Eltern-Modul, eigene Relationen, Felder, Funktionen und Trigger – auch auf Relationen des Eltern-Moduls. Änderungen direkt im Standardmodul gehen beim nächsten Update verloren.
"""},
    # Sources (doc chapters): help/en_us_admin.html #manage-applications #updates #platform-updates;
    # help/en_us_builder.html #application-transfers (+h2) #troubleshooting #application-fails-to-import-in-target-instance
    "module_und_updates": {"title": "Module, Import und Updates", "text": """\
- **Quellen** (Admin › Anwendungen, nur im Wartungsmodus): Official REI3 Repository (Internet nötig), eigenes Repository (eine REI3-Instanz mit der Anwendung „REI3 Repository“) oder manueller Import einer Anwendungsdatei. Löschen einer Anwendung löscht alle ihre Daten.
- **Signatur**: Importiert wird nur, was mit einem vertrauenswürdigen öffentlichen Schlüssel signiert ist (Schlüssel im Admin hinterlegen); der Schlüssel des Official Repository ist vorinstalliert. Export im Builder signiert mit dem eigenen privaten Schlüssel; nur Anwendungen mit „Änderungen exportieren“ werden mit ihrem aktuellen Stand exportiert, alle anderen (Standard) mit dem zuletzt importierten.
- **Import** ist atomar: scheitert ein Teil, wird der ganze Import zurückgerollt, auch über mehrere Anwendungen. Querverweise löst REI3 in bis zu 10 Durchläufen. Typische Ursachen: neues Pflicht-Attribut ohne Standardwert bei vorhandenen Datensätzen; sehr alte Anwendung; Eltern-Update, das ein noch verwendetes Element löscht. Details: Log-Level des Kontexts transfer erhöhen und erneut importieren.
- **Ist REI3 aktuell?** `einstellungen_zeigen bereich=betrieb`: `updateCheckVersion` = zuletzt vom Hersteller gemeldete Version (System-Task updateCheck), Vergleich mit `version` aus `status_abrufen`; leer = noch keine Prüfung gelungen (z. B. ohne Internetzugang).
- **Updates**: Anwendungs-Updates aus dem Repository per Klick oder als Datei; Plattform-Updates durch Austausch der REI3-Dateien (Linux: Dienst stoppen, entpacken, starten). Erst auf einer Testinstanz einspielen.
- Beim Import legt REI3 den signierten Original-Stand je Modul unter `data/transfer/<modul-id>.json` ab; der **Zeitstempel ist der Import-Zeitpunkt** (`dateien_auflisten`, `verzeichnis=transfer`).
- Ablauf im Detail und Transferdatei als Quelle: Thema transfer_import.
- Nach einem abgebrochenen Import oder Änderungen an REI3 vorbei (psql, Skripte): `modell_abgleich` zeigt, wo Datenbank und Modell auseinanderlaufen.
- `releaseBuild` = Stand des Moduls; `releaseBuildApp` = REI3-Build bei der Veröffentlichung. REI3 lehnt Module ab, die einen neueren REI3-Build voraussetzen (`transfer.go`).
- Ein Import enthält die abhängigen Module; REI3 importiert Abhängigkeiten zuerst. Customizing-Module setzen ihr Eltern-Modul voraus.
- Nach dem Import werden neue Zeitpläne geladen; einmalige Einrichtungs-/Migrationsfunktionen laufen dann sofort. Fehler Sekunden bis Minuten nach dem Import-Zeitpunkt gehören meist zur Installation.
- Standardmodule aus dem Official REI3 Repository heißen `lsw_*`. Ihr Code gehört dem Hersteller; Korrekturen dort nur als Hinweis an den Hersteller oder über ein Customizing.
- Nach einem REI3- oder Modul-Update melden Browser mit altem Stand `unknown lookup name` – Seite neu laden.
"""},
    # Sources: handler/api/api.go 35-240 (method, Bearer, URL, GetApiByNames, access.Api, getters, tx,
    # SetSessionConfig_tx, commit -> 503); api_post.go 18-88; api_delete.go; api_get.go 35-100;
    # handler/api_auth/api_auth.go 36-70 (no MFA); login_auth.go 52-56 (maintenance: admins only, also tokens);
    # handler/handler.go 124-135 (errors logged as "aborted <ctx> request" in context server);
    # data/data_import/data_import.go 54-300 (lookups, applyCreate/applyUpdate, NULL skip, encrypted);
    # data/data_set.go 40-100 (AuthorizedRelation/Attributes, loginId -1); data.go 166-194 (policy filter);
    # db_initialize.go 158 (dbTimeoutDataRest 60); callers: csv_upload.go 357, db_sync_exec_load.go 242.
    "pdf_ablauf": {"title": "PDF-Dokumente: Erzeugung, Daten, Rechte, Fehler", "text": """\
Zwei getrennte Wege; Quelle: `spooler/doc_create/`, `www/comps/shared/jsFunction.js` 87–93.
- **Dokument-Vorlage** (Builder › Dokumente, `dokument_zeigen`): Seiten, Felder (Text, Daten, Listen, Flow/Grid), Zustände, Quelle = Abfrage mit Basisrelation und Joins.
  - **Anlegen**: Builder › Modul › PDFs › Neu; rechts Reiter Inhalt (Basisrelation, Joins, Felder auf die Seite ziehen), Zustände, Eigenschaften (Dateiname, Sprache, Titel, Schrift), Seite N (Format, Ränder, Kopf-/Fußzeile); Platzhalter `{PAGE_CUR}`, `{PAGE_END}`, `{DATE_TODAY}`. Speichern, dann „Vorschau“ mit einer Datensatz-ID prüfen, dann über Schaltfläche, Aktion oder Backend öffnen.
  - **Aus dem Formular** (Schaltfläche/Aktion „Dokument öffnen“, `geoeffnetVon`): sofort im Browser-Request mit dem **Login des Benutzers** – Rechte und Richtlinien gelten; fehlt das Leserecht, scheitert die Abfrage.
  - **Aus dem Backend** `instance.pdf_create_attach(doc_id, record_id_load, record_id_attach, attribute_id_attach, callback, value)` bzw. `pdf_create_export(doc_id, record_id_load, file_path, overwrite, callback, value)`: legt nur einen Auftrag in `instance.doc_spool` an. Erzeugt wird im **Spooler** im nächsten Lauf nach dem COMMIT, mit Login **-1**: **ohne Rechte und ohne Richtlinien** (`data/data_get.go` 270, `data/data.go` 168). Bei Rollback entfällt der Auftrag.
- **Daten zum Zeitpunkt der Erzeugung**, nicht des Auftrags: Was zwischen COMMIT und Spoolerlauf geändert wird, steht im PDF.
- **Genau eine Zeile**: Die Quelle wird auf den Datensatz gefiltert und muss genau eine Zeile liefern (`doc_create_data.go` 47). Datensatz gelöscht, Join INNER ohne Partner oder ein Filter schließt ihn aus → Fehler „expected 1 row, got 0“, kein PDF.
- **Ein Versuch**: Der Spooler löscht den Auftrag auch bei Fehler; der Fehler steht nur im REI3-Log, der Callback läuft nicht. Fehlt der Ziel-Datensatz von `attach`, scheitert der Auftrag ebenso.
- **Anhängen**: `attach` schreibt die Datei ins Dateiattribut des Ziel-Datensatzes (als Login -1, ohne Rechteprüfung, `doc_create.go` 185).
- **Spaltenfunktionen** in Listen laufen je Zeile wie in Listen der Oberfläche; ihre Fehler brechen die Erzeugung ab.
- **Im Browser aus HTML**: `app.pdf_create(...)` in einer Frontend-Funktion (`frontend_funktion_zeigen` → `pdfImBrowser`) erzeugt das PDF lokal aus HTML, ohne Vorlage und ohne Server; optional als Datei an `attributeId`/`recordId` gespeichert (mit Rechten des Benutzers). Fehler erscheinen nur in der Browser-Konsole.
- **Analyse** „PDF fehlt/leer“: `dokument_zeigen` (Quelle, Joins INNER?), `erzeugtVon` → `funktion_zeigen` (wann im Ablauf, Rollback?), `log_suche` Text „doc“ bzw. „expected 1 row“, Thema `nebenlaeufigkeit` für Spooler und Callbacks.
"""},
    "api_ablauf": {"title": "Ablauf eines API-Aufrufs (und CSV-Import, DB-Sync)", "text": """\
- **Anmelden**: `POST /api/auth` mit `{"username","password"}` → `{"token": …}` (JWT, Laufzeit `tokenExpiryHours`). Logins mit MFA bekommen über die API **kein** Token. Im **Wartungsmodus** erhalten nur Admins ein Token, bestehende Tokens von Nicht-Admins ebenso: **401**, Log „maintenance mode is active“ (`login_auth.go` 55, `api.go` 74). Fehlversuche zählen für die Bruteforce-Sperre.
- **Aufruf**: `GET|POST|DELETE /api/<modul>/<api>/v<n>[/<datensatz-id>]`. Reihenfolge der Prüfungen mit HTTP-Code: Methode (400) → Token (401) → URL/Version (400) → API vorhanden (404) → Methode für diese API erlaubt (400) → Rolle hat Zugriff auf die API (`access.Api`, 403). Getter: `limit`, `offset`, `verbose`; weitere nur bei GET als Filter.
- **Transaktion**: eine Transaktion je Aufruf, Zeitlimit `dbTimeoutDataRest` (Standard 60 s). `r3.login_id` wird gesetzt – `instance.get_login_id()` und `has_role` in Triggern sehen den API-Login.
- **POST** (`api_post.go`): Body verbose `{"0(relation)":{"attribut":wert}, "2(relation)":{…}}` (Index vor der Klammer zählt; Schlüssel = Spaltentitel oder Attributname) oder mit `?verbose=0` ein Array in Spaltenreihenfolge. Werte eines verbundenen Datensatzes stehen unter **dessen** Join-Index, z. B. `{"0(ticket)":{"subject":"…"},"2(api_profile)":{"id":3}}`. Senden lassen sich nur die Spalten der API-Abfrage (`abfrage_zeigen`); andere Attribute ignoriert REI3, sie können also auch keinen Fehler auslösen. Weiter wie beim CSV-Import (`data_import`, unten). Antwort 200 mit `{"<index>": <datensatz-id>, …}`.
- **GET**: liest über die Abfrage mit Richtlinien (Aktion select), `limit` höchstens `limitMax`. **DELETE** (`/<datensatz-id>` der Basisrelation): ermittelt die verbundenen Datensätze über die Joins und löscht in jedem Join, für den die Abfrage D erlaubt – auch in der Basisrelation nur mit D; Löschrecht und Richtlinien (delete) gelten, Fehler → 409.
- **Import-Logik** (`data_import.FromInterfaceValues_tx`, gemeinsam für API-POST, CSV-Import und DB-Sync):
  - je Join (Index) ein Datensatz; Spalten müssen Attribute sein; **verschlüsselte Attribute gehen nicht**.
  - **Datensatzerkennung**: je Index über den Unique-Index aus „Datensatzerkennung“ (Lookup), mehrere Durchläufe, wenn der Index ein Beziehungsattribut enthält. Ohne Lookup oder ohne Treffer: neuer Datensatz.
  - **C/U der Abfrage** entscheiden: neu und kein C → Datensatz verworfen (auch als Beziehungsziel – die Beziehung bleibt dann **still leer**, kein Fehler); vorhanden und kein U → Werte verworfen, nur verknüpft. Joins (nicht die Basis) mit NULL in einem Pflichtattribut werden übersprungen (Info im Kontext `csv`).
  - Danach `data.Set_tx`: Schreibrecht auf Relation und geänderte Attribute (sonst Fehler „unauthorized“); bei Änderungen bestehender Datensätze filtern Richtlinien (update). Anlegen prüft keine Richtlinie. Datenprotokoll, wenn die Relation eine Aufbewahrung hat.
  - DB-Sync (Spooler) ruft ohne Login auf (`loginId -1`): keine Rechte- und Richtlinienprüfung, `get_login_id()` ist NULL.
- **Trigger** laufen wie bei jedem Schreibzugriff in derselben Transaktion; verzögerte (deferred) erst beim COMMIT.
- **Fehlerbilder**: Fehler beim Speichern (auch BEFORE-/sofortige Trigger, R3_MSG) → **409** mit Meldung; **503** (allgemeine Meldung, Ursache im Log): meist COMMIT-Fehler, also **verzögerte Trigger**; auch Transaktion nicht startbar (DB, Verbindungen, `dbTimeoutDataRest`), Rechte-/Sprach-Cache, API ohne Basisrelation (api.go 141-232). Anders als in der Oberfläche **loggt REI3 jeden API-Abbruch**: Fehler im Kontext `server`, „aborted api request, <Fehler>“ (Anmeldung: „aborted api_auth request“). Erfolgreiche Aufrufe nur als Info im Kontext `api`, ab Log-Level 3.
- **Analyse**: Definition mit `abfrage_zeigen` (`formular` = API-Name bzw. `relation`), Rechte mit `rollenmatrix` (Zeilen „API …“), Überblick mit `modul_karte teil=apis`, Trigger-Kette mit `aufrufweg von=api:modul.api`, Abbrüche mit `log_suche` (`kontext=server`, Text „aborted api“).
"""},
    # Sources: transfer/transfer_import.go 60-200 (zip, one tx, compat fixes, 10 loops, delete triggers first,
    # NotExisting_tx, hash, file move, SchemaChanged_tx), 203-620 (entity order, presets, unprotected presets
    # ignored on last loop), 662-790 (verifyContent, releaseBuildApp, same/newer build skipped, hash unchanged
    # skipped, dependency order); transfer.go 160-190 (sha256 + signature, repoPublicKeys);
    # cluster/cluster_tasks.go 336-361 (schema cache, access renewal, SchedulerRestart);
    # handler/transfer_import/transfer_import.go 80 (admins only); repo/repo_install.go 55.
    "transfer_import": {"title": "Modul-Import im Detail und Transferdatei als Quelle", "text": """\
- **Auslöser**: Admin › Anwendungen (Datei-Upload, nur Admins), Installation/Update aus dem Repository oder Paket-Import. Ein Import zur selben Zeit (Sperre).
- **Prüfen** je Moduldatei: SHA-256 des Inhalts und Signatur gegen die hinterlegten öffentlichen Schlüssel (`repoPublicKeys`); `releaseBuildApp` darf nicht neuer sein als die Plattform. **Übersprungen** wird ein Modul, wenn installiertes `releaseBuild` ≥ Datei (kein Downgrade über den Import) oder der Hash unverändert ist. Reihenfolge nach Abhängigkeiten.
- **Einspielen** in **einer** Transaktion für alle Module: zuerst entfernte Trigger löschen, dann Elemente setzen (Modul, Relationen, Attribute, Sammlungen, APIs, Funktionen, Trigger, Indexe, Formulare, Rollen, …, zuletzt Presets), danach alles löschen, was im Modul nicht mehr vorkommt. Was wegen Abhängigkeiten scheitert, wird im nächsten Durchlauf wiederholt, höchstens 10 Durchläufe („import loop count exceeded“). Ungeschützte Presets, die bis zum letzten Durchlauf scheitern, werden ignoriert.
- **Abschluss**: Hash speichern, Datei nach `transfer/<modul-id>.json` verschieben, COMMIT. Danach Schema-Cache neu laden, **Zugriffsrechte aller Logins neu berechnen** und den Scheduler neu starten – neue einmalige Zeitpläne laufen dann sofort und gleichzeitig (siehe zeitplaene).
- **Log**: alle Schritte als Info im Kontext `transfer` („import loop N started“, „set relation …“, „skipped entity on this run, error: …“) – nur sichtbar mit Log-Level 3 für transfer; dann den Import wiederholen.
- **Transferdatei als Analysequelle**: `{"content":{"module":{…}},"signature":…}`. `module` enthält `relations` (mit `attributes`, `indexes`, `policies`, `presets`), `pgFunctions` (`codeFunction`), `pgTriggers`, `apis` (Abfrage mit Joins, Spalten, Lookups), `roles` (Rechte), `forms`, `menus`, `dependsOn`. Verweise sind UUIDs; Elemente **anderer Module** stehen nur als UUID darin. Die Datei ist der **signierte Stand beim letzten Import**: Änderungen im Builder danach fehlen, Daten und Rollenzuweisungen der Instanz ebenso. Für den laufenden Stand: REImdall-Werkzeuge; für den Vergleich Original ↔ Instanz beides nebeneinander.
"""},
    "dateien": {"title": "Verzeichnisse und Personenbezug", "text": """\
- `transfer`: Original-Module (Modelldaten, kein Personenbezug).
- `export` (`paths.fileExport`, standardmäßig leer = aus): Ziel von `instance.file_export(…)` und `instance.file_export_text(pfad, text)` – z. B. CSV aus Backend-Funktionen; `pdf_create_export` legt Dokumente dort ab. Ohne Pfad scheitert der Export mit „no defined file export path in configuration file“ (Kontext `file`).
- `import` (`paths.fileImport`): Quelle für `instance.file_import(…)`; fehlt die Datei, nur Info („path does not exist“).
- `files`: Dateianhänge (`<uuid[:3]>/<uuid>_<version>`), Klarnamen nur in der Datenbank.
- **Löschen von Dateien** (`scheduler/scheduler_cleanup.go` 94–205): Wird der **Datensatz** gelöscht, verschwindet die Zuordnung sofort (Fremdschlüssel CASCADE, `schema/attribute/attribute_files.go` 12–47). Wird nur die **Datei aus dem Feld** entfernt, bleibt sie `filesKeepDaysDeleted` Tage wiederherstellbar (Admin › Dateien). Von der Platte löscht sie erst der tägliche Task cleanupFiles, wenn kein Datensatz mehr auf sie verweist. Alte Versionen: `fileVersionsKeepCount`/`fileVersionsKeepDays`. Werte: `einstellungen_zeigen bereich=aufbewahrung`.
- **Außer `transfer` können alle Verzeichnisse personenbezogene Daten enthalten.** REImdall zeigt nur Name, Größe, Zeit und Hash; Inhalte nur, wenn der Nutzer ausdrücklich fragt – mit diesem Hinweis.
"""},
    # Analysis path (U22): how to get from a log entry to the cause. Sources: topics logs, zeitplaene,
    # fehlercodes; scheduler.go 475-480 (no args, no login); spooler.go 14-44; db.go 94-96 (r3.login_id only
    # for user requests); PostgreSQL docs "Obtaining Information About an Error" (CONTEXT = call stack, innermost first).
    "weg_fehler_im_log": {"title": "Analyseweg: vom Log-Eintrag zur Ursache", "text": """\
Ein Weg, kein Rezept: jeden Schritt am Befund prüfen und Vermutungen als solche benennen.
1. **Eintrag einordnen** (log_suche): Klasse, SQLSTATE, Zeitpunkt, Häufigkeit. Erster Auftritt kurz nach einem Modul-Import? (module_installiert, dateien_auflisten). Gleichzeitige Fehler mehrerer Zeitpläne sind eigenständig, keine Folgefehler.
2. **Ort finden**: Zeitplan-Fehler nennen in `tasks` die Funktion mit Modul; gleiche Fehler sind zusammengefasst (anzahl). CONTEXT nennt den Aufrufstapel, **innerster Aufruf zuerst** – die erste Funktion mit „line N“ ist die Fehlerstelle, die weiteren sind ihre Aufrufer. Zeitplan-Fehler haben keine CONTEXT-Zeile: Funktion über den Task-Namen öffnen und die passende Anweisung im Code suchen. Leere CONTEXT bei Benutzeraktion: oft verzögerter Trigger oder Ladefehler (`SQL:`-Teil).
3. **Code lesen** (funktion_zeigen): Zeile N im nummerierten Code. Ist es ein Schreibzugriff (schreibtIn), können Trigger der Zielrelation die eigentliche Quelle sein (triggerBeimSchreiben, relation_zeigen). Bei langen Funktionen mit `zeile` oder `suche` nur den Ausschnitt holen. Namen wie ind_/fk_/trg_ mit objekt_aufloesen auflösen.
4. **Aufrufweg klären** (aufrufweg: von = Funktion aus `tasks`/CONTEXT, nach = ind_… aus `objekte`; oder von = ind_…, richtung = rueckwaerts für alle Schreiber und Zeitpläne; Überblick über ein Modul mit modul_karte): Wer hat die Funktion gestartet – Zeitplan (ohne Argumente, ohne angemeldeten Benutzer: get_login_id() ist NULL), Benutzeraktion (login ID im Eintrag), Frontend-Funktion, Trigger, Listenspalte, andere Funktion (genutztVon, aufgerufenVon)? Dieselbe Funktion kann je nach Weg andere Voraussetzungen haben.
5. **Bedingung bestimmen**: Welche Daten oder welcher Zustand lösen den Fehler aus (NULL-Wert, Duplikat, fehlender Datensatz, paralleler Lauf, falscher Typ)? Mit Modell abgleichen: Pflichtattribute, Unique-Indexe, Beziehungen (relation_zeigen). Fachdaten sieht REImdall nicht – dann den Nutzer gezielt fragen.
6. **Ergebnis**: Ursache mit Beleg (Logzeile, Codezeile, Modell) und Sicherheit (belegt / wahrscheinlich / offen); Korrektur im Builder vorschlagen (REImdall ändert nichts). Weitere Stellen mit demselben Aufbau nur nennen, wenn im Code gesehen.
"""},
    # Sources: request_data.go 33-38 (load error + ", SQL: " + query); websocket.go 431-440 (logged as warning, only
    # with websocket log level >= 2); data_get.go 304-316 (joins _rN), 331-338 (policy filter), 345-353 (GROUP BY only
    # for grouped expressions), 423-445 (record aggregator groups by tuple ID), 482 (FROM ... AS "_r0");
    # data_sql.go 23-39 (aliases _rN, "_eN"); www/comps/shared/query.js 62-117 (one expression per column);
    # www/comps/list.js 615 + shared/column.js 26-32 (user choice, hidden, onMobile); PostgreSQL 42803 grouping_error;
    # www/comps/form.js 819-839 (choice filters appended, last choice per user and field).
    "weg_liste_laedt_nicht": {"title": "Analyseweg: Liste oder Formular lädt nicht", "text": """\
Ein Weg, kein Rezept: jeden Schritt am Befund prüfen und Vermutungen als solche benennen.
1. **Eintrag finden** (log_suche, Klasse `ladefehler_sql`, Kontext websocket): REI3 hängt an die Meldung das erzeugte SQL (`, SQL: …`); `details.quelle` ist die Quellrelation `_r0`. Ladefehler sind Warnungen – sie stehen nur im Log, wenn der Websocket-Log-Level mindestens „Fehler & Warnungen“ ist. Fehlt der Eintrag: Level mit `einstellungen_zeigen` (bereich log) prüfen; ist er zu niedrig, den Admin den Level erhöhen lassen.
2. **Abfrage zuordnen** (abfrage_zeigen: modul, relation = quelle; bei 42803 `nur = gruppiert`): Die Aliase im SQL sind dieselben wie in der Ausgabe – `_rN` Relation mit Join-Index N, `"_eN"` N-te Spalte. Mehrere Treffer über Joins, Spalten und Sortierung mit dem SQL abgleichen.
3. **Ursache am SQL prüfen**:
   - **42803** (Spalte muss in GROUP BY stehen oder aggregiert sein): REI3 gruppiert nur nach Spalten mit „gruppiert“. Sobald eine Spalte aggregiert (count, sum, …), muss jede andere sichtbare Spalte gruppiert oder aggregiert sein; das gilt auch für Sortierungen. Die Aggregation „record“ gruppiert zusätzlich nach der Datensatz-ID ihrer Relation.
   - **Funktion in einer Spalte** oder in einem Filter: funktion_zeigen.
   - **42P01/42703** (Relation/Spalte fehlt): Modell und Datenbank weichen ab; mit relation_zeigen vergleichen.
4. **Wer ist betroffen**: Im SQL stehen nur die angezeigten Spalten – ohne eigene Auswahl des Benutzers fehlen im Builder verborgene Spalten und am Mobilgerät die nicht für Mobil markierten; wählt der Benutzer Spalten selbst, gilt seine Auswahl. Liegt die Gruppierung auf einer verborgenen Spalte, fehlt sie im SQL. Ein Gruppierungsfehler kann daher nur bei bestimmter Spaltenauswahl oder nur am Mobilgerät auftreten. Richtlinien fügen je Rolle Filter hinzu. Die login ID im Eintrag nennt den Benutzer.
5. **Leer oder falsche Zeilen ohne Logeintrag**: In abfrage_zeigen Filter lesen – `[Filtersatz …]` gilt nur in diesem Filtersatz (der Benutzer kann einen anderen gewählt haben als den ersten), Variable/Sammlung/Feld in Filtern ist ungesetzt oft leer, Richtlinien filtern je Rolle (rollenmatrix).
6. **Ergebnis**: Ursache mit Beleg (Logzeile, SQL-Ausschnitt, Spalte in abfrage_zeigen) und Sicherheit; Korrektur im Builder benennen (Formular › Feld › Spalte: Gruppierung/Aggregation, Sortierung) und mit der SQL-Vorschau des Felds gegenprüfen lassen. REImdall ändert nichts.
"""},
    # Sources: scheduler.go 79 + 316 (mirror mode only disables listed system tasks), 170 (runs when due),
    # 258-263 (next run computed from the last attempt: one catch-up run, not one per missed run), 420-436 (module
    # schedules only on the cluster master; once-schedules only while date_attempt = 0), 475-480 (no args),
    # 503-560 (intervals; days and longer at at_hour/at_minute in the server's local time); db.go 27 (240 s);
    # www/comps/admin/adminScheduler.js 118 (run now).
    "weg_zeitplan_laeuft_nicht": {"title": "Analyseweg: Zeitplan läuft nicht oder ohne Wirkung", "text": """\
Ein Weg, kein Rezept: jeden Schritt am Befund prüfen und Vermutungen als solche benennen.
1. **Zustand** (zeitplaene_ueberfaellig, gesundheit_pruefen): `scheitert`, `scheitert_einmalig`, `ueberfaellig` oder `nie_gelaufen`? Läuft der Knoten, ist er Cluster-Master?
2. **Kein Versuch**:
   - Modul-Zeitpläne laufen nur auf dem Cluster-Master.
   - Einmalige Zeitpläne lädt der Scheduler nach dem ersten Versuch nie wieder, auch nach einem Fehlschlag nicht.
   - Hat die Funktion überhaupt einen Zeitplan (funktion_zeigen, modul_karte: `[zeitplan …]`)?
   - Uhrzeiten gelten in der Ortszeit des REI3-Servers. Der nächste Lauf wird ab dem letzten Versuch berechnet (Tage und länger: dann zur eingestellten Uhrzeit). Nach einem Stillstand holt REI3 **einen** Lauf nach, nicht jeden verpassten.
   - Im Mirror-Modus ruhen nur einige System-Tasks (Mails, REST, Sicherung, DB-Sync), nicht die Modul-Zeitpläne.
3. **Versuch scheitert** (log_suche, Kontext scheduler; `tasks` nennt die Funktion): weiter wie im Analyseweg weg_fehler_im_log. Typisch für Zeitpläne: Argumente ohne `DEFAULT` (42883, Aufruf ohne Argumente), kein angemeldeter Benutzer (`get_login_id()` NULL), Abbruch nach 240 s, gleichzeitiger Start mit anderen Zeitplänen.
4. **Läuft, wirkt aber nicht**: Code auf frühe Rücksprünge und Bedingungen lesen (funktion_zeigen), was die Funktion schreibt (schreibtIn) und welche Trigger dabei laufen. Ob Daten fehlen, sieht REImdall nicht – gezielt fragen. Eigene Log-Ausgaben der Funktion (Kontext module, mit `app_name`) helfen.
5. **Ergebnis**: Ursache mit Beleg und Sicherheit; Korrektur im Builder nennen. Danach kann ein Admin den Zeitplan unter Admin › Zeitpläne mit „Jetzt ausführen“ starten – bei einmaligen Zeitplänen der einzige Weg.
"""},
    # Sources: request.go 262-265 (frontend exec, any login), scheduler.go 475-480, trigger in the writer's
    # transaction (PostgreSQL docs, triggers), data_get.go 371-384 (functions as list column per row);
    # PostgreSQL docs: constraint triggers are always FOR EACH ROW (CREATE TRIGGER).
    "weg_frontend_pruefen": {"title": "Analyseweg: Frontend-Funktion prüfen (JavaScript, Bruch zum Backend)", "text": """\
Ein Weg, kein Rezept: Kontext vor Urteil, jede Aussage mit Codezeile belegen. Fehler im JavaScript stehen nie im Server-Log – nur Fehler der aufgerufenen Backend-Funktion.
1. **Einstieg**: Vom Formular (aufrufweg von=formular:modul.formular), von der Frontend-Funktion (frontend_funktion_zeigen) oder von einem Log-Eintrag (log_suche: ausFrontend nennt die aufrufenden Frontend-Funktionen). Überblick über alle Frontend-Funktionen eines Moduls: modul_karte teil=frontend.
2. **Auslöser und Kontext**: Wer startet die Funktion (Formular-Ereignis vor/nach öffnen/speichern/löschen, Aktion, Schaltfläche, Feldänderung, Client-Event, Login)? Ist sie an ein Formular gebunden? Nur dann gibt es Feld- und Datensatzfunktionen (praxis_frontend).
3. **Übergaben**: aufrufe zeigt jede Stelle mit Zahl der Argumente gegen die Signatur. Passt die Reihenfolge, nicht nur die Zahl? Woher kommt jeder Wert (Feld, Datensatz-ID, Variable)? Kann er leer/`undefined` sein – dann kommt NULL im Backend an. Für call_frontend prüft REI3 weder Zahl noch Typ.
4. **Weiter ins Backend**: aufrufweg vorwaerts von der Frontend-Funktion zeigt call_backend → Backend-Funktion → Schreibzugriffe → Trigger. Hat die Backend-Funktion den Frontend-Aufruf, und prüft sie selbst Rolle und Datensatz (praxis_backend)?
5. **Zeit**: Wird das Promise von call_backend abgewartet und der Fehlerzweig behandelt (leere `err => { }` verschlucken Fehler)? Folgt ein call_backend direkt auf record_save (nicht abwartbar)? Werden Spooler-Ergebnisse erwartet (Thema nebenlaeufigkeit)?
6. **Verweise**: verweiseOhneZiel (UUID ohne Objekt) und Felder aus einem anderen Formular deuten auf gelöschte oder kopierte Teile; modell_abgleich meldet beides je Modul.
7. **Ergebnis**: Befunde mit Zeile, Sicherheit und Weg (Formular → Funktion → Backend); Korrekturvorschläge als Entwurf (Kernregel).
"""},
    # Sources: www/comps/field.js 938-968 (final field state: form state overrides, 'default' -> readonly without
    # write access, -> required on NOT NULL with write access), 1094-1099 (readonly/hidden fields are always valid);
    # www/comps/form.js 750-758 (state effects on fields, tabs, actions), 1852 (only changed values are saved).
    "weg_formular_pruefen": {"title": "Analyseweg: Formular prüfen (Felder, Zustände, Rechte, Auslöser)", "text": """\
Ein Weg, kein Rezept: Kontext vor Urteil, jede Aussage mit Modellstelle belegen.
1. **Überblick**: formular_zeigen – Basisrelation, Rollen mit Menüzugriff und deren Recht auf die Relation, Feldbaum, Zustandsregeln, Auslöser, geöffnete Formulare; auffaellig sammelt belegbare Brüche. Große Formulare mit teil (felder, zustaende, ausloeser) oder suche.
2. **Feldzustand je Rolle**: REI3 rechnet im Browser: Zustandsregel überschreibt den Feldzustand; „default“ wird ohne Schreibrecht schreibgeschützt, mit Schreibrecht auf ein NOT-NULL-Attribut Pflicht (bei neuen Datensätzen nur ohne Standardwert). Verborgene und schreibgeschützte Felder gelten immer als gültig – eine Pflicht prüft dann erst die Datenbank (23502), außer ein BEFORE-INSERT-Trigger setzt den Wert.
3. **Zustandsregeln**: Für welche Fälle gelten sie (neuer Datensatz, Rolle, Feldwerte, Sammlungen, Variablen)? Widersprechen sich Regeln für dasselbe Feld? Rollen in Bedingungen steuern nur die Anzeige – Schutz kommt aus Relations-/Attributrechten und Richtlinien (rollenmatrix).
4. **Erreichbarkeit und Rechte**: Erreicht eine Rolle das Formular über ein Menü, ohne die Basisrelation lesen zu dürfen? Darf sie Felder schreiben, die das Formular als änderbar zeigt? Andere Wege ins Formular: Listen und Felder anderer Formulare (open_form), form_open in Frontend-Funktionen (aufrufweg rueckwaerts von formular:modul.formular).
5. **Auslöser**: Ereignisse vor/nach öffnen/speichern/löschen, Aktionen, Schaltflächen, Feldänderungen → Frontend-Funktion → call_backend (Argumentzahl gegen Signatur) → Backend → Trigger: weg_frontend_pruefen und aufrufweg. Speichern sendet nur geänderte Werte; Werte, die Backend oder Spooler danach setzen, erscheinen erst nach Neuladen (nebenlaeufigkeit).
6. **Listen im Formular**: Abfrage, Gruppierung, Filter mit abfrage_zeigen formular=…; Ladefehler: weg_liste_laedt_nicht.
7. **Ergebnis**: Befunde mit Feld/Regel/Rolle und Sicherheit; was nur zur Laufzeit entscheidbar ist (Feldwerte, Sammlungsinhalt), als offen kennzeichnen.
"""},
    "weg_funktion_pruefen": {"title": "Analyseweg: Backend-Funktion prüfen (Review)", "text": """\
Ein Weg, kein Rezept: Kontext vor Urteil, jede Aussage mit Codezeile belegen.
1. **Kontext holen** (funktion_zeigen, für JavaScript frontend_funktion_zeigen; der Code ist der Datenbank-Stand – ob er vom Modell abweicht, zeigt modell_abgleich): nummerierter Code, Argumente, Aufrufer (aufgerufenVon, genutztVon), Trigger, Zeitpläne, für Frontend freigegeben, schreibtIn und Trigger der Zielrelationen. Größere Zusammenhänge: modul_karte, aufrufweg (vorwärts: was löst sie aus; rückwärts: wer führt zu ihr).
2. **Zweck und Wege**: Was soll die Funktion leisten? Über welche Wege wird sie erreicht – Zeitplan (ohne Argumente, ohne Benutzer), Frontend (jeder angemeldete Benutzer, beliebige Argumente), Trigger (in der Transaktion des Schreibenden, verzögert erst beim COMMIT), Listenspalte (je Zeile), andere Funktion? Jeder Weg bringt andere Voraussetzungen.
3. **Grenzfälle je Weg** (auch zeitlich: Thema nebenlaeufigkeit): NULL und leere Werte, fehlende Datensätze, doppelte oder gleichzeitige Aufrufe (Unique-Index vorhanden? relation_zeigen), Abbruch mitten im Ablauf (was ist schon geschrieben, was rollt zurück), Laufzeit (Schleifen, REST-Aufrufe), Rechte bei Frontend-Funktionen (rollenmatrix: wer darf die betroffenen Relationen lesen/schreiben; schreibt die Funktion mehr, als die aufrufenden Rollen dürften?).
4. **Maßstab** praxis_backend: Abweichungen begründen, nicht pauschal bemängeln.
5. **Belege im Betrieb** (log_suche mit Funktions- oder Tabellennamen; die Suche trifft auch aufgelöste Indexe): Ist ein vermutetes Problem schon aufgetreten?
6. **Ergebnis**: Befunde nach Gewicht, je mit Zeile und Sicherheit (belegt / wahrscheinlich / offen). Korrekturvorschläge gegen die Regeln von PostgreSQL prüfen, bevor sie genannt werden (z. B. Constraint-Trigger sind immer FOR EACH ROW). Nur Stellen nennen, die im Code gesehen wurden.
"""},
    # Sources: www/comps/shared/jsFunction.js 10 (errFnc), 13-126 (global API), 57-66 (call_frontend/call_backend:
    # ws pgFunction exec, Promise), 126-160 (form-only functions), 168-184 (wrapper: 'use strict', 10 blocked globals);
    # www/comps/form.js 615-680 (form context API); spooler/spooler.go 31-48 (SELECT mod.fn($1..$n), as many
    # placeholders as arguments); cache/cache_schema.go 131-146 (unknown, trigger or not frontend-exec → error);
    # schema/jsFunction/jsFunction.go 98-119 (references stored as UUIDs, dependencies saved); www/websocket.js 114
    # (requests sent with JSON.stringify: undefined in an argument array becomes null).
    "praxis_frontend": {"title": "Frontend-Funktionen (JavaScript) – Aufrufe, Argumente, Fallstricke", "text": """\
Frontend-Funktionen (Builder › Funktionen (front), `app.js_function`) laufen im Browser; anzeigen mit frontend_funktion_zeigen. Sie wirken oft mit Backend-Funktionen zusammen; Fehler entstehen häufig an der Übergabe.
- **Aufruf**: REI3 ruft die Funktion mit `app` als erstem Argument, danach die Argumente aus `code_args`. Der Code läuft in `'use strict'`; `window`, `document`, `location`, `navigator`, `history`, `open`, `setTimeout`, `setInterval`, `XMLHttpRequest`, `WebSocket` sind gesperrt (leere Objekte). Zeilennummern in der Browser-Konsole sind gegenüber `code_function` um mindestens 11 Zeilen REI3-Vorspann verschoben.
- **`app.call_backend(funktion, …args)`** gibt ein Promise zurück (ohne `await`/`then` kommt kein Ergebnis an). REI3 baut `SELECT modul.funktion($1, …, $n)` mit genau so vielen Platzhaltern wie übergebenen Argumenten: Fehlende Argumente sind nur erlaubt, wenn das Backend-Argument einen `DEFAULT` hat; zu viele oder unpassende Typen ergeben einen PostgreSQL-Fehler (z. B. 42883 „function does not exist“, 22P02). JavaScript-`undefined` wird in der Übertragung zu `null` – eine nicht gesetzte Variable kommt also still als NULL an. Die Backend-Funktion braucht die Builder-Option „Frontend-Aufruf“; Trigger-Funktionen sind nicht aufrufbar.
- **`app.call_frontend(funktion, …args)`**: ruft eine andere Frontend-Funktion; Argumente ebenfalls nach Position, ohne Prüfung von Anzahl oder Typ.
- **Formular-Kontext**: Nur in Funktionen, die an ein Formular gebunden sind und aus ihm laufen, gibt es `get_field_value`, `set_field_value(feld, wert, isChg)`, `get_field_value_changed`, `set_field_caption/_error/_focus/_order/_chart`, `get_record_id`, `record_save/_new/_reload/_delete`, `form_close`, `form_set_title`, `form_show_message`, `block_inputs`, `timer_set/_clear`. In globalen Funktionen schreiben sie nur „Function is not available in this context.“ in die Konsole und liefern `undefined`.
- **Global verfügbar**: `get_login_id`, `get_user_id`, `get_role_ids`, `has_role(rolle)`, `get_language_code`, `get_preset_record_id`, `get_variable/set_variable`, `collection_read`, `form_open(formular, datensatz, neuerTab, popUp, maxY, maxX, ersetzen)`, `dialog_show(titel, text, schaltflächen)` (Promise), `pdf_create(…)`, `url_open_as_tab/_window/_download`, `copy_to_clipboard`, `go_back`, `logoff`, `timer_set_global/_clear_global`, `value_store_get/_set`.
- **Variablen** (`app.variable`, global oder je Formular) leben nur im Browser (`www/comps/shared/variable.js` 9-17); ins Backend kommen sie nur als `call_backend`-Argument oder als Filterwert einer Abfrage – beides steuert der Benutzer, also nie eine Schutzschranke. Ungesetzt gilt der Standardwert, sonst `null`. Übersicht: modul_karte teil=variablen; Wege: aufrufweg von=variable:modul.name (vorwaerts: wer liest, rueckwaerts: wer setzt).
- **Verweise** (Felder, Funktionen, Formulare, Rollen, Variablen, Sammlungen) speichert REI3 im Code als UUID; frontend_funktion_zeigen kommentiert sie mit Namen. Ein gelöschtes oder ersetztes Feld hinterlässt eine UUID ohne Namen.
- **Prüffragen**: Passen Anzahl und Reihenfolge der Argumente zwischen Aufrufer und Ziel (ruft zeigt die Signaturen)? Kann ein Argument `undefined`/leer sein, und verträgt das Backend NULL? Wird das Promise abgewartet und ein Fehler behandelt? Läuft die Funktion im richtigen Kontext (Formular oder global)? Die Backend-Seite prüft keine Rolle – `has_role` im Browser schützt nichts (praxis_backend). Reihenfolge und Wartezeiten: Thema nebenlaeufigkeit.
"""},
    # Sources: handler/websocket/websocket.go 73 (hubRequestLimit 10), 272-285 (each message in its own goroutine);
    # request/request.go 25-72 (one DB transaction per websocket transaction, commit at the end); www/comps/form.js
    # 594-595 (record_save returns nothing), 1760 (set is async), 1852 (only changed values are sent);
    # www/comps/shared/jsFunction.js 57-66 (call_backend = own websocket transaction); spooler/spooler.go 14-30
    # (callback in its own transaction); db/db.go 95-98 (login id only set for user requests) and
    # db/db_upgrade/db_upgrade.go 7316-7328 (get_login_id NULL without it); scheduler/scheduler.go 372-405 (spooler
    # tasks); spooler/doc_create/doc_create.go 78-118 (single attempt, job deleted), 121-215 (data read at generation,
    # attach in own transaction, callback(callback_value)); spooler/code_create/code_create.go 65-150 (same for codes),
    # 199 (writes value into the record); spooler/rest_send/rest_send.go 26-27 (5 attempts, 100 per cycle), 143
    # (callback(status, body, callback_value) in the attempt transaction), 72-87 (on error attempt+1, HTTP call repeated), 132-156; spooler/file_process/file_process_create.go 56
    # (callback(file_id, callback_value)); spooler/file_process/file_process_text_read.go 41-47 and
    # file_process_import_text.go 46 (callback arguments).
    "nebenlaeufigkeit": {"title": "Nebenläufigkeit: Frontend, Backend, Spooler (Race Conditions)", "text": """\
Drei Zeitlinien laufen gegeneinander: der Browser (Frontend-Funktionen), Websocket-Transaktionen (Backend) und die Spooler-Aufgaben (PDF, QR-/Barcode, REST, Mail, Dateien). Reihenfolge ist nur garantiert, wo ausdrücklich gewartet wird.
- **Websocket**: Jede Nachricht des Browsers läuft in einer eigenen Goroutine und eigenen Datenbank-Transaktion, serverweit höchstens 10 gleichzeitig. Zwei `app.call_backend` ohne `await`/`then` dazwischen laufen parallel, in beliebiger Reihenfolge, und sehen gegenseitig ihre Änderungen nicht.
- **Speichern**: `app.record_save()` / `record_save_new()` geben nichts zurück – das Speichern läuft asynchron und lässt sich nicht abwarten. Ein `call_backend` direkt danach kann vor dem COMMIT laufen und den alten Stand (oder bei neuen Datensätzen noch keinen Datensatz) sehen. Besser: Logik in einen Trigger bzw. eine Backend-Funktion, die im Speichern selbst läuft, oder das Formular-Ereignis „nach Speichern“ nutzen.
- **Speichern schickt nur geänderte Werte**: Was ein Spooler oder eine andere Sitzung in der Zwischenzeit in andere Attribute schreibt, bleibt erhalten; dasselbe Attribut überschreibt der Letzte. Das offene Formular zeigt Änderungen des Spoolers erst nach Neuladen.
- **Spooler-Aufträge** (`instance.pdf_create_attach/_export`, `qrcode_generate`, `barcode_generate`, `rest_call`, `mail_send`, `file_create/_export/_import…`, `file_text_read…`): Die Funktion schreibt nur einen Auftrag in eine Warteschlange. Er ist erst nach COMMIT der aufrufenden Transaktion sichtbar (bei Rollback entfällt er) und wird im nächsten Zyklus der jeweiligen Aufgabe abgearbeitet (Intervall unter Admin › Aufgaben, typisch 10–30 s). Rückgabewert und Folgezeilen der aufrufenden Funktion sehen also nie das Ergebnis.
- **Daten zum Zeitpunkt der Ausführung**: PDF und Codes lesen die Daten erst bei der Erzeugung, nicht beim Auftrag. Wird der Datensatz dazwischen geändert oder gelöscht, enthält das PDF den neuen Stand bzw. scheitert („record … does not exist“).
- **Ein Versuch bei PDF und Codes**: Der Auftrag wird nach dem Versuch gelöscht, auch bei Fehler; der Fehler steht nur im Log (Kontext doc bzw. code), der Callback läuft dann nicht. REST: bis 5 Versuche, 100 Aufrufe je Zyklus.
- **Callbacks** laufen in einer eigenen Transaktion des Spoolers, **ohne angemeldeten Benutzer** (`instance.get_login_id()` ist NULL) und mit festen Argumenten nach Position – fehlt der passende Parameter, scheitert der Callback mit 42883:
  - PDF, QR-/Barcode: `(callback_value)`
  - REST: `(http_status, body, callback_value)` – in derselben Transaktion wie das Löschen des Auftrags; scheitert der Callback, bleibt der Auftrag stehen und der **ganze HTTP-Aufruf wird wiederholt** (bis 5 Versuche) – die Gegenseite erhält ihn dann mehrfach
  - Datei erzeugen: `(file_id, callback_value)`; Datei-Text lesen: `(inhalt[, callback_value])`; Text-Import: `(dateiname, inhalt)`
- **Prüffragen**: Wartet der Code auf das, was er danach braucht (Promise, Speichern, Spooler-Ergebnis)? Darf dazwischen jemand den Datensatz ändern oder löschen? Was passiert bei zwei gleichzeitigen Klicks (Doppelklick, zwei Benutzer) – schützt ein eindeutiger Index? Passt die Signatur des Callbacks, und braucht er einen Benutzer? Ist der Callback wiederholbar (REST)?
- Werkzeuge: funktion_zeigen (spoolerAuftraege, callbackVon), frontend_funktion_zeigen (ruft, Code), log_suche (Kontexte doc, code, api, mail).
- **Sammlungen** sind je Benutzer im Browser zwischengespeicherte Abfragen: geladen bei Anmeldung und `reauthorized`, neu geladen nur durch `app.collection_update` (Frontend) oder `instance.update_collection` (Backend; als Cluster-Ereignis, bis ~5 s Verzögerung) (`www/comps/app.js` 538-563, 785-790). Schreibt eine Funktion die Relation ohne Aktualisierung, sehen Benutzer bis zur nächsten Anmeldung alte Werte – in Kopfzeilen-Zählern, Zustandsregeln, Filtern. Übersicht: modul_karte teil=sammlungen (mit Schreibern ohne Aktualisierung); Wege: aufrufweg von=sammlung:modul.name.
"""},
    # Best practices (U22). Sources: db_upgrade.go 6620-6684 (get_role_ids/has_role: role UUID, inherited = children); request.go 262-265 + cache_schema.go 142 (any login may exec frontend
    # functions); data/data.go 166 + data_get/set/del (policies only in data layer); db_initialize.go 1152-1158
    # (abort_show_message = RAISE 'R3_MSG'), 1313-1326 (get_login_id NULL without login), 1541-1561 (log app_name);
    # handler_error.go 213 (R3_MSG/23505 ind_ shown to user); scheduler.go 475-480 + db.go 27 (no args, 240 s);
    # attribute.js 6 (date on integer or bigint); PostgreSQL docs: integer range, PL/pgSQL EXECUTE format()/USING,
    # transaction isolation (read committed), trapping errors (EXCEPTION = subtransaction).
    # V19 proposal checks: PostgreSQL docs CREATE TRIGGER (CONSTRAINT only for AFTER ... FOR EACH ROW); db_upgrade.go 6665 (has_role RETURNS BOOLEAN),
    # 6949-6958 (abort_show_message RAISE EXCEPTION); handler/api/api_post.go 18-88 (only API columns, join index).
    "praxis_backend": {"title": "Gute Praxis für Backend-Funktionen", "text": """\
Maßstab für Reviews und Vorschläge; Abweichungen begründen, nicht pauschal bemängeln.
- **Backend-Funktionen mit Frontend-Aufruf** (Builder: „Frontend-Aufruf“, `is_frontend_exec`; nicht zu verwechseln mit Frontend-Funktionen = JavaScript) kann jeder angemeldete Benutzer mit beliebigen Argumenten aufrufen; REI3 prüft keine Rolle, Richtlinien gelten im Backend nicht. Rechte selbst prüfen mit `instance.has_role(instance.get_login_id(), <Rollen-UUID>, true)` – die Rolle als UUID (rollenmatrix zeigt sie), nicht als Name; nur mit `true` zählen Kind-Rollen mit, everyone-Rollen nie. Rückgabe ist BOOLEAN: `IF NOT instance.has_role(instance.get_login_id(), '<uuid>', true) THEN PERFORM instance.abort_show_message('…'); END IF;` (bricht mit RAISE ab). Argumente prüfen (gehört der Datensatz dem Benutzer?), nur Nötiges freigeben.
- **Meldungen an Anwender** mit `instance.abort_show_message(text)`; ein `RAISE` rollt die ganze Transaktion zurück, auch vorher geschriebene Log-Einträge.
- **Log-Aufrufe** mit `app_name` (sonst ohne Modul im Log). Ein Fehler, der protokolliert werden soll, wird im `EXCEPTION`-Block geloggt und dort behandelt; wirft der Block erneut, ist auch der Log-Eintrag weg.
- **Eindeutigkeit** über einen Unique-Index im Builder absichern, nicht durch Prüfen-dann-Einfügen: parallele Transaktionen sehen ihre Daten gegenseitig nicht. Der Index liefert dem Anwender zudem eine verständliche Meldung; im Code `ON CONFLICT` nutzen.
- **Zeitplan-Funktionen** ohne Pflichtargumente (Argumente mit `DEFAULT`), ohne Annahme eines angemeldeten Benutzers, mit Laufzeit deutlich unter 240 s; idempotent, weil mehrere Pläne gleichzeitig starten.
- **Datum/Zeit** als Unix-Sekunden in `bigint` (Attribute und Variablen); `integer` läuft 2038 über. Datum, Zeit und Datum+Zeit nicht mischen.
- **NULL bedenken**: Verkettung und `replace()` mit NULL ergeben NULL, `IF x = NULL` ist nie wahr; `COALESCE` bzw. `IS NULL` verwenden, Pflichtattribute im Modell setzen.
- **Dynamisches SQL** nur mit `format('%I', …)`/`%L` oder `EXECUTE … USING`, nie mit Verkettung von Eingaben.
- **Keine festen Werte**: Platzhalter statt Namen, `instance.get_preset_record_id(preset)` statt fester IDs, keine Adressen, Pfade oder Geheimnisse im Code.
- **Vorschläge prüfen** (häufige Fehler in Entwürfen): Constraint-Trigger laufen immer `FOR EACH ROW` (PostgreSQL); `instance.has_role` liefert BOOLEAN (nie NULL) und erwartet die Rollen-UUID; `instance.abort_show_message` bricht selbst ab (kein `RETURN` danach nötig); Werte über die API nur für Spalten der API-Abfrage und unter dem Join-Index ihrer Relation (api_ablauf); Felder, Relationen und Funktionsnamen nur verwenden, wenn ein Werkzeug sie gezeigt hat.
- **EXCEPTION-Blöcke** gezielt: sie kosten eine Subtransaktion und verbergen Fehler, wenn sie nichts loggen oder melden.
"""},
}

# Search terms that lead to a topic: handbuch_lesen offers them in its fixed value list next to the
# topic names, so a model asking for "wartung" gets betriebszustaende instead of a rejected call.
# Taken from real calls without a matching topic (audit logs .15/.16, 10.–11.12.2026). Lower case,
# a-z, 0-9 and "_"; each term belongs to one topic and is no topic name (checked by build.py).
# No REI3 statements here, so no source references needed.
ALIASES = {
    "betriebszustaende": ["wartung", "wartungsmodus", "builder_modus", "lizenz", "knoten"],
    "rollen_und_zugriff": ["rechte", "rollen", "richtlinien", "benutzer", "verschluesselung", "anmeldung", "sitzungen", "ausblenden", "abmelden", "mfa", "ldap", "oauth"],
    "sicherung_cluster": ["leistung", "sicherung", "backup", "cluster"],
    "api_ablauf": ["api", "csv_import", "db_sync"],
    "schnittstellen": ["rest", "mail"],
    "abfragen": ["volltextsuche", "sammlungen", "suchleisten", "suche", "spalten"],
    "weg_formular_pruefen": ["zustandsregeln"],
    "elemente_daten": ["duplikate", "relationen", "attribute", "indexe", "trigger", "vorgaben"],
    "elemente_oberflaeche": ["formulare", "felder", "menues", "variablen", "widgets", "uebersetzungen"],
    "plattform": ["zertifikate", "config_json"],
    "zeitplaene": ["scheduler"],
    "transfer_import": ["transferdatei", "import"],
    "module_und_updates": ["update", "updates"],
    "fehlercodes": ["sqlstate", "sperre", "deadlock"],
    "nebenlaeufigkeit": ["race_condition"],
    "dateien": ["verzeichnisse", "dateien_loeschen"],
    "pdf_ablauf": ["pdf"],
    "praxis_backend": ["plpgsql"],
    "praxis_frontend": ["javascript"],
}

HINTS = {
    # status
    "status:wartungsmodus": "Wartungsmodus: normaler Arbeitszustand, nur Admins können sich anmelden. Auf Entwicklungsinstanzen oft dauerhaft – kein Befund.",
    "status:builder": "Builder-Modus aktiv: es wird gerade entwickelt; Änderungen an Modell und Code sind zu erwarten.",
    "status:lizenz_ohne": "Keine Lizenz hinterlegt (lizenzVerwendet=false): Logins unbegrenzt, lizenzAktiv=false ist normal.",
    "status:lizenz_abgelaufen": "Lizenz hinterlegt, aber nicht aktiv: Logins werden gesperrt, lizenzpflichtige Funktionen (LDAP, OAuth-Mail) fallen aus.",
    "status:knoten_still": "Letzter Check-in liegt mehrere Minuten zurück: Knoten läuft nicht oder hängt.",
    # schedules
    "befund:scheitert_einmalig": "Einmaliger Zeitplan ist gescheitert und läuft nie wieder automatisch (auch nicht nach Neustart oder Knotenstart; erneut nur bei Neuinstallation). Ursache beheben, dann als Admin manuell ausführen.",
    "befund:scheitert": "Letzter Versuch nach letztem Erfolg: die Funktion scheitert bei jedem Lauf; Fehler im Log-Kontext scheduler.",
    "befund:ueberfaellig": "Letzter Erfolg liegt länger als Intervall × Toleranz zurück: Zeitplan läuft nicht (Knoten/Cluster-Master, deaktiviert) oder scheitert.",
    "befund:nie_gelaufen": "Noch kein Versuch, obwohl fällig. Bei System-Tasks: Zählung beginnt beim Knotenstart.",
    # settings (einstellungen_zeigen bereich=log): log/log.go 214, config/config.go 172-191,
    # handler/websocket/websocket.go 439 (failure = warning), request/request.go 54 (payload = info)
    "einstellung:log": "Ein Eintrag steht nur im Log, wenn sein Level ≤ dem Level des Kontexts ist. Ladefehler von Listen sind Warnungen im Kontext websocket (ab 2); Level 3 schreibt alle Anfragen mit Nutzdaten.",
    # log classes
    "klasse:zeitplan_fehler": "Fehler einer zeitgesteuerten Funktion oder eines System-Tasks; ohne CONTEXT-Zeile. Jede Funktion läuft in eigener Transaktion, gleichzeitige Fehler sind keine Folgefehler. Funktion (und von ihr aufgerufene) mit funktion_zeigen ansehen.",
    "klasse:fehler_aktion": "Unerwarteter Fehler einer Benutzeraktion; CONTEXT nennt Funktion und Zeile (kann leer sein).",
    "klasse:ladefehler_sql": "Fehler beim Laden einer Liste/eines Formulars; Ursache meist die Konfiguration (Spalten, Gruppierung, Filter), nicht Backend-Code. Abfrage mit abfrage_zeigen (relation = details.quelle); Analyseweg weg_liste_laedt_nicht.",
    "klasse:versionsabweichung_client": "Browser mit altem Stand nach einem Update; Seite neu laden. Kein Serverfehler.",
    "klasse:modul_log": "Eigener Log-Eintrag eines Moduls; Inhalt und Bedeutung legt das Modul fest.",
    "klasse:anfrage_abbruch": "Abgebrochene HTTP-Anfrage (details.schnittstelle, z. B. api, api_auth, csv_upload). Bei api: 409 = Fehler beim Speichern (Meldung folgt im Text, auch R3_MSG aus Triggern), 503 = meist COMMIT, also verzögerter Trigger. Ablauf im Thema api_ablauf.",
    "klasse:rest_aufruf": "REST-Verkehr (ein- oder ausgehend); als Info normal.",
    # sqlstate
    "sqlstate:23505": "Doppelter Wert in einem Unique-Index; Tabelle und Spalten stehen in objekte (sonst objekt_aufloesen).",
    "sqlstate:23503": "Fremdschlüssel verletzt: Verweis auf fehlenden oder Löschen eines referenzierten Datensatzes.",
    "sqlstate:23502": "Pflichtattribut (NOT NULL) leer.",
    "sqlstate:22P02": "Wert passt nicht zum Zieltyp (z. B. Text in Zahl/UUID).",
    "sqlstate:22012": "Division durch null.",
    "sqlstate:P0001": "RAISE EXCEPTION im Code; mit R3_MSG eine gewollte Meldung an den Anwender.",
    "sqlstate:42883": "Funktion mit diesen Argumenten fehlt; bei Zeitplänen meist Argumente ohne DEFAULT (Zeitplan ruft ohne Argumente auf).",
    "sqlstate:42703": "Spalte fehlt – Modell geändert, Code oder Konfiguration nicht angepasst.",
    "sqlstate:42P01": "Tabelle fehlt – Relation umbenannt/gelöscht oder falsches Schema.",
    "sqlstate:42803": "Spalte fehlt im GROUP BY; häufig Listen mit Aggregation.",
    "sqlstate:42601": "Syntaxfehler in SQL/PL/pgSQL.",
    "sqlstate:42501": "Fehlende Rechte.",
    "sqlstate:25006": "Schreibversuch in einer lesenden Transaktion.",
    "sqlstate:40001": "Serialisierungsfehler bei parallelen Zugriffen; Wiederholung hilft meist.",
    "sqlstate:40P01": "Deadlock zwischen parallelen Transaktionen.",
    "sqlstate:57014": "Zeitlimit überschritten (Oberfläche 300 s, REST 60 s).",
    "sqlstate:57P01": "Verbindung vom Server beendet, typisch bei PostgreSQL-Neustart; einmalig harmlos.",
    "sqlstate:53300": "Zu viele Datenbankverbindungen.",
    "sqlstate:0A000": "Plan-Cache nach Schemaänderung; REI3 behandelt das als erwartet.",
    # spools
    "spool:mail_spool": "Mails: Wiederholung je Mail-Konto nach dessen Einstellungen; hohe Versuchszahl = Versand scheitert dauerhaft.",
    "spool:rest_spool": "REST: höchstens 5 Versuche, danach bleibt der Eintrag liegen und wird nicht mehr versucht.",
    "spool:file_spool": "Dateien: Einträge werden auch bei Fehler gelöscht; Fehler stehen im Log-Kontext file.",
    "spool:doc_spool": "Dokumente: ein Versuch; bei Fehler gelöscht (Log-Kontext doc).",
    "spool:code_spool": "QR-/Barcodes: ein Versuch; bei Fehler gelöscht (Log-Kontext code).",
    "spool:db_sync_send_spool": "DB-Synchronisation; Fehler im Log-Kontext dbSync.",
    # system tasks (by name)
    "task:adminMails": "System-Task: Hinweismails an Admins (täglich).",
    "task:backupRun": "System-Task: integrierte Sicherung (stündlich geprüft, nur wenn Sicherungen konfiguriert sind).",
    "task:cleanupBruteforce": "System-Task: Sperrliste für Anmeldeversuche leeren (täglich, je Knoten).",
    "task:cleanupDataLogs": "System-Task: alte Änderungsprotokolle löschen (täglich).",
    "task:cleanupFiles": "System-Task: nicht mehr referenzierte Dateien löschen (täglich).",
    "task:cleanupLogs": "System-Task: System-Log älter als logsKeepDays löschen (täglich).",
    "task:cleanupTempDir": "System-Task: Temp-Verzeichnis leeren (täglich).",
    "task:clusterCheckIn": "System-Task: Lebenszeichen des Knotens (60 s, je Knoten).",
    "task:clusterProcessEvents": "System-Task: Cluster-Ereignisse verarbeiten (5 s, je Knoten); einzelne 57P01-Fehler nach PostgreSQL-Neustart sind harmlos.",
    "task:codesGenerate": "System-Task: QR-/Barcodes erzeugen (15 s).",
    "task:dbOptimize": "System-Task: Datenbankpflege (etwa monatlich).",
    "task:dbSync": "System-Task: Datenbank-Synchronisation (15 s).",
    "task:docsGenerate": "System-Task: Dokumente/PDF erzeugen (15 s).",
    "task:filesProcess": "System-Task: Datei-Spool verarbeiten (10 s).",
    "task:httpCertRenew": "System-Task: erneuertes HTTPS-Zertifikat laden (täglich, je Knoten).",
    "task:importLdapLogins": "System-Task: LDAP-Import (15 min, Lizenz nötig).",
    "task:mailAttach": "System-Task: Mail-Anhänge an Datensätze hängen (30 s).",
    "task:mailRetrieve": "System-Task: Mails abholen (60 s).",
    "task:mailSend": "System-Task: Mails versenden (10 s).",
    "task:repoCheck": "System-Task: Updates im Official REI3 Repository prüfen (täglich).",
    "task:restExecute": "System-Task: REST-Aufrufe ausführen (15 s).",
    "task:systemMsgMaintenance": "System-Task: Wartungsmodus nach Systemnachricht setzen (30 s).",
    "task:updateCheck": "System-Task: neue REI3-Version prüfen (täglich, beim ersten Start sofort); ohne Internet scheitert er mit Zeitüberschreitung – harmlos.",
    # relation_zeigen
    "art:spooler": "Spooler-Aufträge (PDF, QR-/Barcode, REST, Mail, Dateien) werden nur in eine Warteschlange geschrieben, erst nach COMMIT sichtbar und im nächsten Aufgabenzyklus in eigener Transaktion ohne angemeldeten Benutzer ausgeführt; der Callback bekommt feste Argumente nach Position. Thema nebenlaeufigkeit.",
    "art:frontend_funktion": "Frontend-Funktion (JavaScript im Browser): Fehler erscheinen in der Browser-Konsole, nicht im REI3-Log – außer Fehlern der über app.call_backend aufgerufenen Backend-Funktion (Websocket-Log). call_backend übergibt Argumente nach Position; JavaScript-undefined kommt als NULL an. Thema praxis_frontend.",
    "art:frontend_aufruf": "Backend-Funktion mit Frontend-Aufruf (Builder-Option; nicht zu verwechseln mit Frontend-Funktionen = JavaScript): jeder angemeldete Benutzer kann sie mit beliebigen Argumenten aufrufen; REI3 prüft keine Rolle, Richtlinien gelten nicht. Eigene Rechte- und Argumentprüfung im Code nötig (Thema praxis_backend).",
    "art:trigger": "Trigger laufen in der Transaktion des Schreibenden (Oberfläche, API, Funktion, Zeitplan); ein Fehler im Trigger erscheint als Fehler des Schreibenden. Code mit funktion_zeigen ansehen.",
    "art:trigger_verzoegert": "Verzögerter Constraint-Trigger (deferred): läuft erst beim COMMIT der schreibenden Transaktion. Sein Fehler bricht die schreibende Funktion am Ende ab – ohne Zeilenangabe in ihrem Code; Ursache im Trigger-Code suchen.",
    "art:policy": "Policies filtern Zeilen je Rolle nur beim Zugriff über Oberfläche und API; Backend-Funktionen, Trigger und Zeitpläne umgehen sie. Es gilt die erste passende Policy.",
    "art:preset": "Presets sind vom Modul vorgegebene Datensätze; REI3 legt sie beim Import an und aktualisiert sie. Geschützte Presets können Anwender nicht löschen.",
    # objekt_aufloesen
    "art:leere_id": "Null-UUID: der Aufrufer (meist der Client) hat keine ID mitgegeben – z. B. Feld/Liste ohne gesetzte Relation oder veralteter Browser-Stand.",
    "art:unique_index": "Unique-Index eines Moduls: verhindert doppelte Werte in den genannten Spalten.",
    "art:fremdschluessel": "Fremdschlüssel eines Beziehungsattributs: Spalte verweist auf die Zieltabelle.",
    "art:rei3_system": "Regel einer Tabelle von REI3 selbst (Schema app = Modell aus dem Builder, instance… = Betrieb und Verwaltung): der Fehler entstand beim Speichern im Builder oder in der Admin-Oberfläche, nicht in Anwendungsdaten. Bei app.*: Zeitpunkt mit aenderungen abgleichen; der Name nennt Tabelle und Spalten (z. B. query_choice_query_id_name_key = Filtersatz-Name doppelt in einer Abfrage).",
    "art:regel": "Regel in einem Modulschema, deren Name nicht von REI3 stammt (REI3 benennt ind_/fk_/pk_ nach Modell-IDs): vermutlich am Builder vorbei angelegt – modell_abgleich prüft das.",
}

# Log message patterns (case-insensitive substring) -> meaning; first match wins, checked before SQLSTATE.
PATTERNS = [
    {"match": "maintenance mode is active, only admins may login", "text": "Anmeldeversuch eines Nicht-Admins im Wartungsmodus; erwartetes Verhalten."},
    {"match": "failed to authenticate user", "text": "Anmeldung gescheitert (z. B. abgelaufenes Token, falsches Passwort); einzeln normal, gehäuft von einer Adresse = Hinweis auf Angriff."},
    {"match": "token expired", "text": "Anmelde-Token abgelaufen (Gültigkeit tokenExpiryHours); Anwender muss sich neu anmelden."},
    {"match": "unknown lookup name", "text": "Browser mit altem Stand nach Update; Seite neu laden."},
    {"match": "unknown relation '00000000-0000-0000-0000-000000000000'", "text": "Anfrage ohne Relation (Null-UUID): Feld/Liste ohne gesetzte Relation oder veralteter Browser-Stand."},
    {"match": "empty function body or missing returns", "text": "Im Builder wurde eine Backend-Funktion ohne Rumpf oder RETURNS gespeichert; Fehler des Entwicklers, kein Betriebsfehler."},
    {"match": "failed to create thumbnail", "text": "Vorschaubild nicht erzeugt (ImageMagick/Ghostscript); betrifft nur die Vorschau, die Datei selbst ist da."},
    {"match": "check for platform updates from official website", "text": "Update-Prüfung gescheitert, meist kein Internetzugang; harmlos."},
    {"match": "context deadline exceeded", "text": "Zeitüberschreitung beim Warten auf eine Gegenstelle (Netzwerk/Server)."},
    {"match": "no defined file export path", "text": "Dateiexport ohne konfiguriertes Exportverzeichnis (paths.fileExport leer); Export-Aufträge gehen verloren."},
    {"match": "no defined file import path", "text": "Dateiimport ohne konfiguriertes Importverzeichnis (paths.fileImport leer)."},
    {"match": "path already exists", "text": "Exportziel existiert und Überschreiben war nicht erlaubt."},
    {"match": "is unable to send (attempt", "text": "Mailversand gescheitert; wird je Mail-Konto erneut versucht."},
    {"match": "failed to retrieve from", "text": "Mail-Abruf vom Konto gescheitert (Server, Zugangsdaten, OAuth)."},
    {"match": "failed to execute rest call", "text": "REST-Aufruf gescheitert; höchstens 5 Versuche, dann bleibt er im rest_spool liegen."},
    {"match": "unable to generate document", "text": "Dokument nicht erzeugt; Auftrag gelöscht, muss neu erzeugt werden."},
    {"match": "unable to generate code", "text": "QR-/Barcode nicht erzeugt; Auftrag gelöscht."},
    {"match": "failed to connect or bind", "text": "LDAP-Verbindung oder Anmeldung gescheitert."},
    {"match": "no backup jobs active", "text": "Keine Sicherung konfiguriert; Info."},
    {"match": "backup directory not defined", "text": "Sicherung aktiv, aber kein Sicherungsverzeichnis gesetzt."},
    {"match": "upgrade not successful", "text": "REI3-Upgrade der Datenbank gescheitert; Instanz prüfen."},
    {"match": "terminating connection due to administrator command", "text": "Verbindung vom PostgreSQL-Server beendet (Neustart o. Ä.); einmalig harmlos."},
]

# Coverage of the official REI3 documentation shipped in the source (www/help/en_us_admin.html,
# www/help/en_us_builder.html): every h1/h2 chapter id -> handbook topic, or "-: reason" if left out
# on purpose. build.py --rei3 <source> fails on unmapped or stale ids.
DOCS = {
    "admin": {
        "table-of-contents": "-: Inhaltsverzeichnis",
        "introduction": "-: Einleitung ohne Inhalt",
        "deployment-models": "plattform", "dedicated": "plattform", "stand-alone": "plattform",
        "portable": "plattform", "docker": "plattform",
        "technical-requirements": "plattform", "server": "plattform", "clients": "plattform",
        "installation": "plattform", "on-windows-server": "plattform", "on-a-linux-server": "plattform",
        "first-access-to-rei3": "plattform",
        "configuration": "plattform", "ssl-certificates": "plattform", "proxies": "plattform",
        "configuration-file": "plattform",
        "general-administration": "betriebszustaende", "maintenance-mode": "betriebszustaende",
        "builder-mode": "betriebszustaende",
        "authentication-and-authorization": "rollen_und_zugriff",
        "manage-applications": "module_und_updates",
        "backup-and-recovery": "sicherung_cluster", "database": "sicherung_cluster",
        "updates": "module_und_updates", "platform-updates": "module_und_updates",
        "preparing-a-new-postgresql-database": "plattform",
        "clustering-and-system-performance": "sicherung_cluster",
        "cloud-operations": "plattform",
    },
    "builder": {
        "table-of-contents": "-: Inhaltsverzeichnis",
        "introduction": "-: Einleitung ohne Inhalt",
        "the-builder": "entwicklung", "getting-started": "entwicklung",
        "installing-applications-as-reference": "entwicklung", "creating-your-own-applications": "entwicklung",
        "data-storage": "elemente_daten", "relations": "elemente_daten", "attributes": "elemente_daten",
        "relationships": "elemente_daten", "presets": "elemente_daten", "indexing": "elemente_daten",
        "triggers": "elemente_daten", "change-logs": "elemente_daten",
        "policies": "rollen_und_zugriff", "roles-and-access-management": "rollen_und_zugriff",
        "presentation-and-user-interfaces": "elemente_oberflaeche", "forms": "elemente_oberflaeche",
        "queries": "abfragen", "columns": "abfragen",
        "help-articles": "elemente_oberflaeche", "translations": "elemente_oberflaeche",
        "icons": "elemente_oberflaeche", "menus": "elemente_oberflaeche",
        "functions": "funktionen", "frontend-functions": "funktionen", "backend-functions": "funktionen",
        "variables": "elemente_oberflaeche",
        "apis": "schnittstellen", "calling-apis": "schnittstellen", "search-bars": "abfragen",
        "pdf-generation": "schnittstellen", "generating-pdfs-via-templates": "schnittstellen",
        "generating-pdfs-via-html": "schnittstellen",
        "collections": "abfragen", "widgets": "elemente_oberflaeche", "client-events": "schnittstellen",
        "building-on-applications": "entwicklung", "extension-scenarios": "entwicklung",
        "important-considerations": "entwicklung",
        "application-transfers": "module_und_updates", "exporting-applications": "module_und_updates",
        "importing-applications": "module_und_updates", "hosting-a-repository": "module_und_updates",
        "optimizing-for-mobile-devices": "elemente_oberflaeche",
        "working-with-emails": "schnittstellen", "sending-an-email": "schnittstellen",
        "receiving-emails": "schnittstellen",
        "date-and-time-management": "datum_und_zeit", "user-sync": "rollen_und_zugriff",
        "end-to-end-encryption": "rollen_und_zugriff", "how-to-use-2": "rollen_und_zugriff",
        "encrypt-for-multiple-users": "rollen_und_zugriff", "encrypt-for-groups": "rollen_und_zugriff",
        "limitations": "rollen_und_zugriff",
        "csv-import-and-export": "schnittstellen",
        "troubleshooting": "module_und_updates",
        "application-fails-to-import-in-target-instance": "module_und_updates",
        "application-causes-sql-errors": "abfragen",
        "data-display-fields-not-showing-expected-records": "abfragen",
    },
}
