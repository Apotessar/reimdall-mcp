# MCP-Clients anbinden · Connecting MCP clients

[Deutsch](#deutsch) · [English](#english)

---

## Deutsch

Anbindung von Claude Code und Qwen Code an eine laufende REImdall Instanz. Installation und `config.json`: siehe [README](README.md#installation).

| Client | Linux | Windows |
|---|---|---|
| Claude Code 2.1.352 (Protokoll 2026-07-28) | getestet 18.12.2026 | getestet 18.12.2026 (Windows 11 Pro 26200) |
| Qwen Code 0.29.8 (Protokoll 2025-11-25) | getestet 10.12.2026 | getestet 18.12.2026 (Windows 11 Pro 26200, Node 26) |
| Claude Desktop 19.28495.1, Code-Bereich | ungetestet | getestet 19.12.2026 (Abschnitt 4c) |
| Claude Desktop 19.28495.1, Chat | ungetestet | nicht ohne Token im Klartext (Abschnitt 4c) |
| Qwen Code Desktop 0.30.3 | ungetestet | getestet 18.12.2026 (Abschnitt 4d) |

Benötigt werden drei Dinge: **Adresse** (`https://<host>:8443/mcp`), **Token** (aus `auth.tokens` in `config.json`) und das **Zertifikat** des Servers.

### 1. Zertifikat holen

REImdall erzeugt beim ersten Start ein selbstsigniertes Zertifikat `/opt/reimdall/data/cert.crt`. Beide Clients laufen auf Node.js bzw. dessen TLS-Stack und lehnen es ab, solange es ihnen nicht als vertrauenswürdig bekannt gemacht wird. `NODE_TLS_REJECT_UNAUTHORIZED=0` ist kein Ersatz: Es schaltet die Prüfung für alle Verbindungen ab.

Das Zertifikat gilt nur für die Namen, die es enthält: Hostname, `localhost` und die IP-Adressen beim ersten Start. Prüfen auf dem Server:

```sh
openssl x509 -in /opt/reimdall/data/cert.crt -noout -ext subjectAltName
```

Die Adresse im Client muss einer dieser Einträge sein. Für einen anderen DNS-Namen: eigenes Zertifikat in `web.cert`/`web.key` eintragen oder `data/cert.*` löschen und REImdall auf einem Host neu starten, dessen Hostname passt.

**Weg A – mit SSH-Zugang zum Server** (Linux und Windows 10/11 mit OpenSSH):

```sh
mkdir -p ~/.reimdall && scp <user>@<host>:/opt/reimdall/data/cert.crt ~/.reimdall/reimdall-ca.crt   # Linux
mkdir -Force $HOME\.reimdall; scp <user>@<host>:/opt/reimdall/data/cert.crt $HOME\.reimdall\reimdall-ca.crt   # Windows PowerShell¹
```

**Weg B – ohne SSH-Zugang:** Das Zertifikat direkt vom Endpunkt holen und den Fingerabdruck mit dem vergleichen, den der Administrator auf dem Server abliest. Ohne diesen Vergleich könnte ein Angreifer im Netz sein eigenes Zertifikat unterschieben.

Administrator, auf dem Server:

```sh
openssl x509 -in /opt/reimdall/data/cert.crt -noout -fingerprint -sha256
```

Linux:

```sh
mkdir -p ~/.reimdall
openssl s_client -connect <host>:8443 </dev/null 2>/dev/null | openssl x509 > ~/.reimdall/reimdall-ca.crt
openssl x509 -in ~/.reimdall/reimdall-ca.crt -noout -fingerprint -sha256
```

Windows PowerShell:

```powershell
$h = '<host>'; mkdir -Force $HOME\.reimdall | Out-Null
$tcp = [Net.Sockets.TcpClient]::new($h, 8443)
$ssl = [Net.Security.SslStream]::new($tcp.GetStream(), $false, { $true })   # nur zum Abholen: Prüfung folgt per Fingerabdruck
$ssl.AuthenticateAsClient($h)
$c = [Security.Cryptography.X509Certificates.X509Certificate2]::new($ssl.RemoteCertificate); $tcp.Close()
"-----BEGIN CERTIFICATE-----`n" + [Convert]::ToBase64String($c.RawData, 'InsertLineBreaks') + "`n-----END CERTIFICATE-----" |
  Set-Content -Encoding ascii $HOME\.reimdall\reimdall-ca.crt
'SHA256 ' + (([Security.Cryptography.SHA256]::Create().ComputeHash($c.RawData) | ForEach-Object { $_.ToString('X2') }) -join ':')
```

Stimmen die beiden Fingerabdrücke nicht überein, die Datei löschen und den Administrator fragen.

¹ Diese eine Zeile ist nicht wörtlich getestet; auf der Windows-Testmaschine wurde Weg B geprüft (18.12.2026).

Mehrere REImdall-Server: die PEM-Dateien einfach aneinanderhängen (`cat a.crt b.crt > reimdall-ca.crt`).

### 2. Umgebungsvariablen

`NODE_EXTRA_CA_CERTS` wird nur beim **Start** des Clients gelesen. Die Variable gehört deshalb in die Shell-Umgebung, nicht in eine Datei, die der Client selbst lädt (z. B. `~/.qwen/.env`).

Linux (`~/.profile` oder `~/.bashrc`, danach neue Shell; Skripte ohne Login-Shell lesen `~/.profile` nicht):

```sh
export NODE_EXTRA_CA_CERTS=$HOME/.reimdall/reimdall-ca.crt
export REIMDALL_TOKEN=<token>
```

Windows (dauerhaft für den Benutzer, danach neues Terminal):

```powershell
setx NODE_EXTRA_CA_CERTS "$HOME\.reimdall\reimdall-ca.crt"
setx REIMDALL_TOKEN "<token>"
```

Der Token gehört nicht in Dateien, die eingecheckt werden. In den Beispielen unten wird er über die Umgebungsvariable eingesetzt.

### 3. Verbindung prüfen (ohne KI)

```sh
curl -sS --cacert ~/.reimdall/reimdall-ca.crt https://<host>:8443/mcp \
  -H "Authorization: Bearer $REIMDALL_TOKEN" \
  -H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' \
  -d '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"curl","version":"1"}}}'
```

Unter Windows in Git Bash ausführen; das mitgelieferte `curl.exe` geht auch, in PowerShell mit `$env:REIMDALL_TOKEN` und dem JSON in einer Datei (`--data-binary '@body.json'`). Erwartet: JSON mit `"instructions":"REImdall liest eine REI3-Instanz …"`. `401` = Token falsch; `self-signed certificate` = Zertifikat nicht angegeben; keine Verbindung = Dienst aus oder Port 8443 in der Firewall gesperrt (REImdall hört auf `web.listen`, Standard `0.0.0.0`).

### 4a. Claude Code

Unter Windows braucht Claude Code Git für Windows (Git Bash). Der Installer legt `claude.exe` in `%USERPROFILE%\.local\bin` ab, trägt das aber nicht in PATH ein.

Für alle Projekte des Benutzers:

```sh
claude mcp add --transport http --scope user reimdall https://<host>:8443/mcp \
  --header 'Authorization: Bearer ${REIMDALL_TOKEN}'
```

Die einfachen Anführungszeichen sind wichtig: So landet `${REIMDALL_TOKEN}` wörtlich in der Konfiguration und wird erst beim Verbinden ersetzt, der Token steht nicht in der Datei. Unter Windows PowerShell ebenfalls einfache Anführungszeichen verwenden.

Alternativ für ein Projekt (`--scope project`) eine `.mcp.json` im Projektverzeichnis:

```json
{
  "mcpServers": {
    "reimdall": {
      "type": "http",
      "url": "https://<host>:8443/mcp",
      "headers": { "Authorization": "Bearer ${REIMDALL_TOKEN}" }
    }
  }
}
```

Server aus `.mcp.json` muss man einmal freigeben: `claude` im Projekt starten und bestätigen. Bis dahin zeigt `claude mcp list` „Pending approval“.

**Werkzeuge freigeben** (REImdall liest nur): in `.claude/settings.json` bzw. `~/.claude/settings.json`

```json
{ "permissions": { "allow": ["mcp__reimdall"] } }
```

Prüfen: `claude mcp list` zeigt `reimdall … ✔ Connected` oder die Ursache des Fehlers; in einer Sitzung `/mcp`. Claude Code lädt die bis zu 26 Werkzeuge bei Bedarf über seine Werkzeugsuche nach, das ist normal.

### 4b. Qwen Code

`~/.qwen/settings.json` (Windows: `%USERPROFILE%\.qwen\settings.json`):

```json
{
  "mcpServers": {
    "reimdall": {
      "httpUrl": "https://<host>:8443/mcp",
      "headers": { "Authorization": "Bearer $REIMDALL_TOKEN" },
      "timeout": 60000,
      "trust": true
    }
  }
}
```

- `httpUrl` (nicht `url`): `url` meint bei Qwen Code das veraltete HTTP+SSE, das REImdall nicht spricht.
- `$REIMDALL_TOKEN` kann auch in `~/.qwen/.env` stehen, `NODE_EXTRA_CA_CERTS` dagegen nicht (siehe Schritt 2).
- `trust: true` erspart die Bestätigung jedes Aufrufs; vertretbar, weil REImdall nur liest.
- Laut Qwen-Doku verbindet sich Qwen Code in einem nicht vertrauenswürdigen Ordner (Ordnerfreigabe aktiv) mit keinem MCP-Server, auch nicht mit denen aus `~/.qwen/settings.json`.

Gleichwertig per Befehl (einfache Anführungszeichen, damit der Platzhalter wörtlich gespeichert wird):

```sh
qwen mcp add --transport http --scope user --trust reimdall https://<host>:8443/mcp \
  --header 'Authorization: Bearer ${REIMDALL_TOKEN}'
```

Mit `--scope project` landet der Eintrag in `.qwen/settings.json` des Projekts und muss mit `qwen mcp approve reimdall` freigegeben werden. Die Freigabe hängt am eingesetzten Token: Nach einem Tokenwechsel steht der Server wieder auf „Pending approval“.

Prüfen: `qwen mcp list` zeigt `reimdall … Connected`; in Qwen Code zeigt `/mcp` die Werkzeuge.

### 4c. Claude Desktop

**Code-Bereich** (getestet unter Windows): Er übernimmt die mit `claude mcp add --scope user` angelegten Server aus `~/.claude.json` **nicht** und gibt `NODE_EXTRA_CA_CERTS` aus den Benutzervariablen nicht an die Sitzung weiter. Es funktioniert so:

1. Im Projektordner eine `.mcp.json` wie in Abschnitt 4a anlegen (`${REIMDALL_TOKEN}` wird aus den Benutzervariablen ersetzt).
2. Das Zertifikat in `~/.claude/settings.json` (Windows: `%USERPROFILE%\.claude\settings.json`) eintragen; die CLI nutzt den Eintrag ebenfalls:

   ```json
   { "env": { "NODE_EXTRA_CA_CERTS": "C:\\Users\\<user>\\.reimdall\\reimdall-ca.crt" } }
   ```

3. Claude Desktop ganz beenden (Infobereich → Beenden) und neu starten, im Code-Bereich eine Sitzung **in diesem Ordner** öffnen (nicht ohne Ordner) und den Server `reimdall` freigeben.

**Chat** (getestet unter Windows): Ein Custom Connector (Einstellungen → Connectors) ist ausgeschlossen: Die Verbindung geht von Anthropics Cloud aus, braucht eine öffentliche Adresse und Port 443. Lokale Server in `claude_desktop_config.json` (`%APPDATA%\Claude\`) sind nur als Programm vorgesehen, für REImdall also über eine Brücke wie `npx mcp-remote <url> --header …`. Claude Desktop gibt diesen Programmen aber weder Benutzervariablen weiter noch ersetzt es Platzhalter in ihrem `env`-Block; der Token müsste im Klartext in der Datei stehen. Ohne Token weicht `mcp-remote` auf OAuth aus und scheitert an der Registrierung (`HTTP 404`). Diese Variante wird hier nicht empfohlen.

### 4d. Qwen Code Desktop

Getestet unter Windows: Qwen Code Desktop bringt eine eigene Laufzeit mit, nutzt aber dasselbe `%USERPROFILE%\.qwen` wie die CLI. Server und Modell aus Abschnitt 4b gelten ohne weitere Einrichtung, die Benutzervariablen (`NODE_EXTRA_CA_CERTS`, `REIMDALL_TOKEN`) kommen an. Standard-Arbeitsordner ist `Documents\Qwen`.

### Fehlerbilder

| Symptom | Ursache |
|---|---|
| Claude Code: kein reimdall-Werkzeug in der Sitzung, keine Meldung; `claude mcp list` zeigt `UNABLE_TO_VERIFY_LEAF_SIGNATURE` | `NODE_EXTRA_CA_CERTS` fehlt oder zeigt auf ein anderes Zertifikat |
| Qwen Code: `qwen mcp list` zeigt „Disconnected“ | wie oben; unter Linux oft Start ohne Login-Shell, sodass `~/.profile` nicht gelesen wurde; unter Windows nach `setx` kein neues Terminal geöffnet |
| Claude Desktop, Code-Bereich: „unable to verify the first certificate“ | `NODE_EXTRA_CA_CERTS` fehlt im `env`-Block von `~/.claude/settings.json` (Abschnitt 4c) |
| Claude Desktop, Code-Bereich: kein reimdall-Werkzeug | Server nur in `~/.claude.json` statt in `.mcp.json` des Ordners, oder Sitzung ohne Ordner |
| `HTTP 401`, „Server rejected the configured Authorization header“ | Token falsch oder Variable im Client nicht gesetzt |
| Zertifikatsfehler trotz `NODE_EXTRA_CA_CERTS` (Name passt nicht) | Adresse nicht im Zertifikat, siehe Schritt 1 |
| verbunden, aber nur `status_abrufen` arbeitet | kein Versionspaket für diese REI3-Version |
| weniger Werkzeuge als erwartet | Token hat nur Profil `betrieb` oder `review` |
| `begriff_suchen` fehlt | UI-Index nicht neben dem Versionspaket installiert |

### Hinweise zur Nutzung

- REImdall spricht Deutsch. Fragen in jeder Sprache sind möglich; das Modell ruft die Werkzeuge mit deutschen Begriffen auf. Die Server-Anweisungen erklären dem Modell den Einstieg, eine eigene `CLAUDE.md`/`QWEN.md` ist nicht nötig.
- Ein guter erster Satz: „Wie steht es um den Betrieb der REI3-Instanz?“ (→ `gesundheit_pruefen`) oder „Was wurde im Builder geändert?“ (→ `aenderungen`).

---

## English

How to connect Claude Code or Qwen Code to a running REImdall. Installation and `config.json`: see the [README](README.md#installation-1).

| Client | Linux | Windows |
|---|---|---|
| Claude Code 2.1.352 (protocol 2026-07-28) | tested 2026-12-18 | tested 2026-12-18 (Windows 11 Pro 26200) |
| Qwen Code 0.29.8 (protocol 2025-11-25) | tested 2026-12-10 | tested 2026-12-18 (Windows 11 Pro 26200, Node 26) |
| Claude Desktop 19.28495.1, Code tab | untested | tested 2026-12-19 (section 4c) |
| Claude Desktop 19.28495.1, chat | untested | not without a plain-text token (section 4c) |
| Qwen Code Desktop 0.30.3 | untested | tested 2026-12-18 (section 4d) |

Three things are needed: the **address** (`https://<host>:8443/mcp`), a **token** (from `auth.tokens` in `config.json`) and the server's **certificate**.

### 1. Fetch the certificate

On first start REImdall creates a self-signed certificate `/opt/reimdall/data/cert.crt`. Both clients use Node.js or its TLS stack and reject it until it is made trusted. `NODE_TLS_REJECT_UNAUTHORIZED=0` is no substitute: it disables verification for every connection.

The certificate is only valid for the names it contains: host name, `localhost` and the IP addresses present at first start. Check on the server:

```sh
openssl x509 -in /opt/reimdall/data/cert.crt -noout -ext subjectAltName
```

The address used by the client must be one of these. For another DNS name, configure a dedicated certificate in `web.cert`/`web.key`, or delete `data/cert.*` and restart REImdall on a host whose name matches.

**Option A – with SSH access to the server** (Linux and Windows 10/11 with OpenSSH):

```sh
mkdir -p ~/.reimdall && scp <user>@<host>:/opt/reimdall/data/cert.crt ~/.reimdall/reimdall-ca.crt   # Linux
mkdir -Force $HOME\.reimdall; scp <user>@<host>:/opt/reimdall/data/cert.crt $HOME\.reimdall\reimdall-ca.crt   # Windows PowerShell¹
```

**Option B – without SSH access:** fetch the certificate from the endpoint and compare its fingerprint with the one the administrator reads on the server. Without that comparison an attacker on the network could slip in their own certificate.

Administrator, on the server:

```sh
openssl x509 -in /opt/reimdall/data/cert.crt -noout -fingerprint -sha256
```

Linux:

```sh
mkdir -p ~/.reimdall
openssl s_client -connect <host>:8443 </dev/null 2>/dev/null | openssl x509 > ~/.reimdall/reimdall-ca.crt
openssl x509 -in ~/.reimdall/reimdall-ca.crt -noout -fingerprint -sha256
```

Windows PowerShell:

```powershell
$h = '<host>'; mkdir -Force $HOME\.reimdall | Out-Null
$tcp = [Net.Sockets.TcpClient]::new($h, 8443)
$ssl = [Net.Security.SslStream]::new($tcp.GetStream(), $false, { $true })   # fetch only: verified by fingerprint below
$ssl.AuthenticateAsClient($h)
$c = [Security.Cryptography.X509Certificates.X509Certificate2]::new($ssl.RemoteCertificate); $tcp.Close()
"-----BEGIN CERTIFICATE-----`n" + [Convert]::ToBase64String($c.RawData, 'InsertLineBreaks') + "`n-----END CERTIFICATE-----" |
  Set-Content -Encoding ascii $HOME\.reimdall\reimdall-ca.crt
'SHA256 ' + (([Security.Cryptography.SHA256]::Create().ComputeHash($c.RawData) | ForEach-Object { $_.ToString('X2') }) -join ':')
```

If the two fingerprints differ, delete the file and ask the administrator.

¹ This one line is not tested verbatim; option B was checked on the Windows test machine (2026-12-18).

Several REImdall servers: concatenate the PEM files (`cat a.crt b.crt > reimdall-ca.crt`).

### 2. Environment variables

`NODE_EXTRA_CA_CERTS` is read only when the client **starts**. It belongs in the shell environment, not in a file the client loads itself (such as `~/.qwen/.env`).

Linux (`~/.profile` or `~/.bashrc`, then open a new shell; scripts without a login shell do not read `~/.profile`):

```sh
export NODE_EXTRA_CA_CERTS=$HOME/.reimdall/reimdall-ca.crt
export REIMDALL_TOKEN=<token>
```

Windows (persistent for the user, then open a new terminal):

```powershell
setx NODE_EXTRA_CA_CERTS "$HOME\.reimdall\reimdall-ca.crt"
setx REIMDALL_TOKEN "<token>"
```

Keep the token out of files that get committed. The examples below insert it from the environment variable.

### 3. Check the connection (no AI)

```sh
curl -sS --cacert ~/.reimdall/reimdall-ca.crt https://<host>:8443/mcp \
  -H "Authorization: Bearer $REIMDALL_TOKEN" \
  -H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' \
  -d '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"curl","version":"1"}}}'
```

On Windows run it in Git Bash; the bundled `curl.exe` works too, in PowerShell with `$env:REIMDALL_TOKEN` and the JSON in a file (`--data-binary '@body.json'`). Expected: JSON containing `"instructions":"REImdall liest eine REI3-Instanz …"`. `401` = wrong token; `self-signed certificate` = certificate not given; no connection = service down or port 8443 blocked by the firewall (REImdall listens on `web.listen`, default `0.0.0.0`).

### 4a. Claude Code

On Windows Claude Code needs Git for Windows (Git Bash). The installer puts `claude.exe` in `%USERPROFILE%\.local\bin` but does not add it to PATH.

For all of the user's projects:

```sh
claude mcp add --transport http --scope user reimdall https://<host>:8443/mcp \
  --header 'Authorization: Bearer ${REIMDALL_TOKEN}'
```

The single quotes matter: `${REIMDALL_TOKEN}` is stored literally and expanded only when connecting, so the token is not written to the file. Use single quotes in Windows PowerShell too.

Alternatively, per project (`--scope project`), a `.mcp.json` in the project directory:

```json
{
  "mcpServers": {
    "reimdall": {
      "type": "http",
      "url": "https://<host>:8443/mcp",
      "headers": { "Authorization": "Bearer ${REIMDALL_TOKEN}" }
    }
  }
}
```

Servers from `.mcp.json` must be approved once: start `claude` in the project and confirm. Until then `claude mcp list` shows "Pending approval".

**Allow the tools** (REImdall only reads): in `.claude/settings.json` or `~/.claude/settings.json`

```json
{ "permissions": { "allow": ["mcp__reimdall"] } }
```

Check: `claude mcp list` shows `reimdall … ✔ Connected` or the cause of the failure; inside a session use `/mcp`. Claude Code loads the up to 26 tools on demand through its tool search; that is expected.

### 4b. Qwen Code

`~/.qwen/settings.json` (Windows: `%USERPROFILE%\.qwen\settings.json`):

```json
{
  "mcpServers": {
    "reimdall": {
      "httpUrl": "https://<host>:8443/mcp",
      "headers": { "Authorization": "Bearer $REIMDALL_TOKEN" },
      "timeout": 60000,
      "trust": true
    }
  }
}
```

- `httpUrl` (not `url`): in Qwen Code `url` means the deprecated HTTP+SSE transport, which REImdall does not speak.
- `$REIMDALL_TOKEN` may also live in `~/.qwen/.env`; `NODE_EXTRA_CA_CERTS` may not (see step 2).
- `trust: true` skips confirming each call; acceptable because REImdall only reads.
- According to the Qwen docs, in an untrusted folder (folder trust enabled) Qwen Code connects to no MCP server, including those from `~/.qwen/settings.json`.

Equivalent as a command (single quotes keep the placeholder literal):

```sh
qwen mcp add --transport http --scope user --trust reimdall https://<host>:8443/mcp \
  --header 'Authorization: Bearer ${REIMDALL_TOKEN}'
```

With `--scope project` the entry goes to the project's `.qwen/settings.json` and must be approved with `qwen mcp approve reimdall`. The approval is bound to the resolved token: after a token change the server is back to "Pending approval".

Check: `qwen mcp list` shows `reimdall … Connected`; inside Qwen Code `/mcp` lists the tools.

### 4c. Claude Desktop

**Code tab** (tested on Windows): it does **not** pick up servers added with `claude mcp add --scope user` (`~/.claude.json`), and it does not pass `NODE_EXTRA_CA_CERTS` from the user environment to the session. This works:

1. Create a `.mcp.json` in the project folder as in section 4a (`${REIMDALL_TOKEN}` is resolved from the user environment).
2. Add the certificate to `~/.claude/settings.json` (Windows: `%USERPROFILE%\.claude\settings.json`); the CLI uses this entry too:

   ```json
   { "env": { "NODE_EXTRA_CA_CERTS": "C:\\Users\\<user>\\.reimdall\\reimdall-ca.crt" } }
   ```

3. Quit Claude Desktop completely (tray → Quit), start it again, open a Code session **in this folder** (not without a folder) and approve the server `reimdall`.

**Chat** (tested on Windows): a custom connector (Settings → Connectors) is ruled out: the connection comes from Anthropic's cloud and needs a public address and port 443. Local servers in `claude_desktop_config.json` (`%APPDATA%\Claude\`) are programs only, so REImdall needs a bridge such as `npx mcp-remote <url> --header …`. Claude Desktop, however, neither passes user environment variables to these programs nor expands placeholders in their `env` block; the token would have to be stored in plain text in the file. Without a token `mcp-remote` falls back to OAuth and fails at client registration (`HTTP 404`). This variant is not recommended here.

### 4d. Qwen Code Desktop

Tested on Windows: Qwen Code Desktop ships its own runtime but uses the same `%USERPROFILE%\.qwen` as the CLI. Server and model from section 4b apply without further setup, and the user environment variables (`NODE_EXTRA_CA_CERTS`, `REIMDALL_TOKEN`) arrive. The default working folder is `Documents\Qwen`.

### Troubleshooting

| Symptom | Cause |
|---|---|
| Claude Code: no reimdall tool in the session, no message; `claude mcp list` shows `UNABLE_TO_VERIFY_LEAF_SIGNATURE` | `NODE_EXTRA_CA_CERTS` missing or pointing to another certificate |
| Qwen Code: `qwen mcp list` shows "Disconnected" | as above; on Linux often started without a login shell, so `~/.profile` was not read; on Windows no new terminal opened after `setx` |
| Claude Desktop, Code tab: "unable to verify the first certificate" | `NODE_EXTRA_CA_CERTS` missing from the `env` block of `~/.claude/settings.json` (section 4c) |
| Claude Desktop, Code tab: no reimdall tool | server only in `~/.claude.json` instead of the folder's `.mcp.json`, or session without a folder |
| `HTTP 401`, "Server rejected the configured Authorization header" | wrong token, or variable not set for the client |
| certificate error despite `NODE_EXTRA_CA_CERTS` (name mismatch) | address not in the certificate, see step 1 |
| connected, but only `status_abrufen` works | no version package for this REI3 version |
| fewer tools than expected | token has only profile `betrieb` or `review` |
| `begriff_suchen` missing | UI index not installed next to the version package |

### Usage notes

- REImdall speaks German. Questions may be asked in any language; the model calls the tools with German terms. The server instructions tell the model where to start; no separate `CLAUDE.md`/`QWEN.md` is needed.
- A good first question: "How is the REI3 instance doing?" (→ `gesundheit_pruefen`) or "What changed in the Builder?" (→ `aenderungen`).
