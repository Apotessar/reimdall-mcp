# MCP-Clients anbinden · Connecting MCP clients

[Deutsch](#deutsch) · [English](#english)

---

## Deutsch

Anbindung von Claude Code, Claude Desktop, Qwen Code und Qwen Code Desktop an eine laufende REImdall-Instanz. Installation und `config.json`: siehe [README](README.md#installation).

Benötigt werden die **Adresse** `https://<host>:8443/mcp`, ein **Token** aus `auth.tokens` in `config.json` und das **Zertifikat** des Servers. Schritte 1–3 gelten für alle Clients, danach folgt der Abschnitt des jeweiligen Clients.

### 1. Zertifikat holen

REImdall nutzt ein selbstsigniertes Zertifikat (`/opt/reimdall/data/cert.crt`). Die Clients vertrauen ihm erst, wenn es in `NODE_EXTRA_CA_CERTS` steht (Schritt 2). `NODE_TLS_REJECT_UNAUTHORIZED=0` ist kein Ersatz: Es schaltet die Prüfung für alle Verbindungen ab.

**Mit SSH-Zugang zum Server:**

```sh
mkdir -p ~/.reimdall && scp <user>@<host>:/opt/reimdall/data/cert.crt ~/.reimdall/reimdall-ca.crt                # Linux
mkdir -Force $HOME\.reimdall; scp <user>@<host>:/opt/reimdall/data/cert.crt $HOME\.reimdall\reimdall-ca.crt   # Windows PowerShell
```

**Ohne SSH-Zugang:** Zertifikat vom Endpunkt holen und den Fingerabdruck mit dem des Administrators vergleichen. Ohne diesen Vergleich könnte ein Angreifer im Netz ein eigenes Zertifikat unterschieben.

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

Weichen die Fingerabdrücke ab: Datei löschen, Administrator fragen. Mehrere REImdall-Server: PEM-Dateien aneinanderhängen (`cat a.crt b.crt > reimdall-ca.crt`).

### 2. Umgebungsvariablen setzen

Die Clients lesen `NODE_EXTRA_CA_CERTS` nur beim Start. Deshalb gehört die Variable in die Benutzerumgebung, nicht in eine Datei des Clients wie `~/.qwen/.env`. Alle Client-Konfigurationen unten setzen den Token als `${REIMDALL_TOKEN}` ein; er steht in keiner von ihnen im Klartext.

Linux (`~/.profile` oder `~/.bashrc`, danach neue Login-Shell):

```sh
export NODE_EXTRA_CA_CERTS=$HOME/.reimdall/reimdall-ca.crt
export REIMDALL_TOKEN=<token>
```

Windows (dauerhaft für den Benutzer, danach neues Terminal bzw. Programm neu starten):

```powershell
setx NODE_EXTRA_CA_CERTS "$HOME\.reimdall\reimdall-ca.crt"
setx REIMDALL_TOKEN "<token>"
```

### 3. Verbindung prüfen (ohne KI)

Linux oder Git Bash unter Windows:

```sh
curl -sS --cacert ~/.reimdall/reimdall-ca.crt https://<host>:8443/mcp \
  -H "Authorization: Bearer $REIMDALL_TOKEN" \
  -H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' \
  -d '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"curl","version":"1"}}}'
```

Erwartet: JSON mit `"instructions":"REImdall liest eine REI3-Instanz …"`. Andere Antworten: siehe [Fehlerbilder](#fehlerbilder).

### 4a. Claude Code

Unter Windows wird Git für Windows benötigt; der Installer legt `claude.exe` in `%USERPROFILE%\.local\bin` ab, ohne es in PATH einzutragen.

```sh
claude mcp add --transport http --scope user reimdall https://<host>:8443/mcp \
  --header 'Authorization: Bearer ${REIMDALL_TOKEN}'
```

Einfache Anführungszeichen (auch in PowerShell), damit `${REIMDALL_TOKEN}` wörtlich gespeichert und erst beim Verbinden ersetzt wird.

Werkzeuge ohne Rückfrage erlauben (REImdall liest nur), in `~/.claude/settings.json`:

```json
{ "permissions": { "allow": ["mcp__reimdall"] } }
```

Prüfen: `claude mcp list` zeigt `reimdall … ✔ Connected` oder die Fehlerursache.

### 4b. Claude Desktop

**Code-Bereich:** Er übernimmt die Server aus Abschnitt 4a nicht und gibt `NODE_EXTRA_CA_CERTS` aus der Benutzerumgebung nicht an die Sitzung weiter. Stattdessen:

1. Im Projektordner eine `.mcp.json` anlegen:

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

2. Das Zertifikat in `~/.claude/settings.json` eintragen (gilt auch für die CLI):

   ```json
   { "env": { "NODE_EXTRA_CA_CERTS": "C:\\Users\\<user>\\.reimdall\\reimdall-ca.crt" } }
   ```

3. Claude Desktop ganz beenden (Infobereich → Beenden), neu starten, eine Code-Sitzung **in diesem Ordner** öffnen und den Server `reimdall` freigeben.

**Chat:** nicht unterstützt. Custom Connectors verbinden sich aus Anthropics Cloud und brauchen eine öffentliche Adresse auf Port 443. Lokale Server in `claude_desktop_config.json` erhalten weder Benutzervariablen noch ersetzte Platzhalter; der Token müsste im Klartext in der Datei stehen.

### 4c. Qwen Code und Qwen Code Desktop

Beide lesen `~/.qwen/settings.json` (Windows: `%USERPROFILE%\.qwen\settings.json`):

```json
{
  "mcpServers": {
    "reimdall": {
      "httpUrl": "https://<host>:8443/mcp",
      "headers": { "Authorization": "Bearer ${REIMDALL_TOKEN}" },
      "timeout": 60000,
      "trust": true
    }
  }
}
```

- `httpUrl`, nicht `url`: `url` steht bei Qwen Code für das veraltete HTTP+SSE.
- `trust: true` erlaubt die Werkzeuge ohne Rückfrage (REImdall liest nur).
- Mit der CLI gleichwertig: `qwen mcp add --transport http --scope user --trust reimdall https://<host>:8443/mcp --header 'Authorization: Bearer ${REIMDALL_TOKEN}'`.
- Ein Eintrag mit `--scope project` muss mit `qwen mcp approve reimdall` freigegeben werden, nach jedem Tokenwechsel erneut.
- Laut Qwen-Doku verbindet sich Qwen Code in einem nicht vertrauenswürdigen Ordner mit keinem MCP-Server.

Prüfen: `qwen mcp list` zeigt `reimdall … Connected`. Qwen Code Desktop braucht keine weitere Einrichtung.

### Fehlerbilder

| Symptom | Ursache und Abhilfe |
|---|---|
| `self-signed certificate`, `UNABLE_TO_VERIFY_LEAF_SIGNATURE`, „unable to verify the first certificate“; Claude Code meldet in der Sitzung nichts, Qwen Code zeigt „Disconnected“ | `NODE_EXTRA_CA_CERTS` fehlt oder zeigt auf ein anderes Zertifikat. Nach dem Setzen neues Terminal bzw. Programm neu starten; unter Linux eine Login-Shell. Claude Desktop, Code-Bereich: Eintrag in `~/.claude/settings.json` (Abschnitt 4b) |
| Zertifikatsfehler trotz `NODE_EXTRA_CA_CERTS`, Name passt nicht | Die Adresse steht nicht im Zertifikat. Enthalten sind Hostname, `localhost` und die IP-Adressen beim ersten Start (`openssl x509 -in /opt/reimdall/data/cert.crt -noout -ext subjectAltName`). Abhilfe: eigenes Zertifikat in `web.cert`/`web.key` oder `data/cert.*` löschen und REImdall neu starten |
| `HTTP 401`, „Server rejected the configured Authorization header“ | Token falsch oder `REIMDALL_TOKEN` im Client nicht gesetzt |
| keine Verbindung | Dienst aus oder Port 8443 in der Firewall gesperrt (REImdall hört auf `web.listen`, Standard `0.0.0.0`) |
| Claude Desktop, Code-Bereich: kein reimdall-Werkzeug | Server nicht in `.mcp.json` des Ordners oder Sitzung ohne Ordner |
| „Pending approval“ | Projekt-Server noch nicht freigegeben (Claude: beim Start bestätigen; Qwen: `qwen mcp approve`) |
| verbunden, aber nur `status_abrufen` arbeitet | kein Versionspaket für diese REI3-Version |
| weniger Werkzeuge als erwartet | Token hat nur Profil `betrieb` oder `review`; `begriff_suchen` fehlt ohne UI-Index |

### Hinweise zur Nutzung

- REImdall spricht Deutsch. Fragen sind in jeder Sprache möglich; das Modell ruft die Werkzeuge mit deutschen Begriffen auf. Die Server-Anweisungen erklären dem Modell den Einstieg, eine eigene `CLAUDE.md`/`QWEN.md` ist nicht nötig.
- Guter Einstieg: „Wie steht es um den Betrieb der REI3-Instanz?“ (→ `gesundheit_pruefen`) oder „Was wurde im Builder geändert?“ (→ `aenderungen`).

### Getestete Versionen

| Client | Linux | Windows 11 Pro (26200) |
|---|---|---|
| Claude Code 2.1.352 (Protokoll 2026-07-28) | 18.12.2026 | 18.12.2026 |
| Claude Desktop 19.28495.1, Code-Bereich | – | 19.12.2026 |
| Qwen Code 0.29.8 (Protokoll 2025-11-25) | 10.12.2026 | 18.12.2026 (Node 26) |
| Qwen Code Desktop 0.30.3 | – | 18.12.2026 |

Nicht wörtlich getestet: die Windows-Zeile mit `scp` in Schritt 1 (geprüft wurde der Weg ohne SSH) und `qwen mcp add --scope user` (geprüft mit `--scope project`).

---

## English

Connecting Claude Code, Claude Desktop, Qwen Code and Qwen Code Desktop to a running REImdall instance. Installation and `config.json`: see the [README](README.md#installation-1).

Three things are needed: the **address** `https://<host>:8443/mcp`, a **token** from `auth.tokens` in `config.json` and the server's **certificate**. Steps 1–3 apply to all clients, followed by the section for the client in use.

### 1. Fetch the certificate

REImdall uses a self-signed certificate (`/opt/reimdall/data/cert.crt`). The clients trust it only once it is listed in `NODE_EXTRA_CA_CERTS` (step 2). `NODE_TLS_REJECT_UNAUTHORIZED=0` is no substitute: it disables verification for every connection.

**With SSH access to the server:**

```sh
mkdir -p ~/.reimdall && scp <user>@<host>:/opt/reimdall/data/cert.crt ~/.reimdall/reimdall-ca.crt                # Linux
mkdir -Force $HOME\.reimdall; scp <user>@<host>:/opt/reimdall/data/cert.crt $HOME\.reimdall\reimdall-ca.crt   # Windows PowerShell
```

**Without SSH access:** fetch the certificate from the endpoint and compare its fingerprint with the administrator's. Without that comparison an attacker on the network could slip in their own certificate.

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

If the fingerprints differ: delete the file, ask the administrator. Several REImdall servers: concatenate the PEM files (`cat a.crt b.crt > reimdall-ca.crt`).

### 2. Set environment variables

The clients read `NODE_EXTRA_CA_CERTS` only at startup, so it belongs in the user environment, not in a client file such as `~/.qwen/.env`. All client configurations below insert the token as `${REIMDALL_TOKEN}`; none of them holds it in plain text.

Linux (`~/.profile` or `~/.bashrc`, then a new login shell):

```sh
export NODE_EXTRA_CA_CERTS=$HOME/.reimdall/reimdall-ca.crt
export REIMDALL_TOKEN=<token>
```

Windows (persistent for the user, then a new terminal or a restart of the program):

```powershell
setx NODE_EXTRA_CA_CERTS "$HOME\.reimdall\reimdall-ca.crt"
setx REIMDALL_TOKEN "<token>"
```

### 3. Check the connection (no AI)

Linux, or Git Bash on Windows:

```sh
curl -sS --cacert ~/.reimdall/reimdall-ca.crt https://<host>:8443/mcp \
  -H "Authorization: Bearer $REIMDALL_TOKEN" \
  -H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' \
  -d '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"curl","version":"1"}}}'
```

Expected: JSON containing `"instructions":"REImdall liest eine REI3-Instanz …"`. Other responses: see [Troubleshooting](#troubleshooting).

### 4a. Claude Code

On Windows, Git for Windows is required; the installer puts `claude.exe` in `%USERPROFILE%\.local\bin` without adding it to PATH.

```sh
claude mcp add --transport http --scope user reimdall https://<host>:8443/mcp \
  --header 'Authorization: Bearer ${REIMDALL_TOKEN}'
```

Single quotes (in PowerShell too), so `${REIMDALL_TOKEN}` is stored literally and expanded only when connecting.

Allow the tools without prompting (REImdall only reads), in `~/.claude/settings.json`:

```json
{ "permissions": { "allow": ["mcp__reimdall"] } }
```

Check: `claude mcp list` shows `reimdall … ✔ Connected` or the cause of the failure.

### 4b. Claude Desktop

**Code tab:** it does not pick up the servers from section 4a and does not pass `NODE_EXTRA_CA_CERTS` from the user environment to the session. Instead:

1. Create a `.mcp.json` in the project folder:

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

2. Add the certificate to `~/.claude/settings.json` (applies to the CLI too):

   ```json
   { "env": { "NODE_EXTRA_CA_CERTS": "C:\\Users\\<user>\\.reimdall\\reimdall-ca.crt" } }
   ```

3. Quit Claude Desktop completely (tray → Quit), start it again, open a Code session **in this folder** and approve the server `reimdall`.

**Chat:** not supported. Custom connectors connect from Anthropic's cloud and need a public address on port 443. Local servers in `claude_desktop_config.json` get neither user environment variables nor expanded placeholders; the token would have to be stored in plain text in the file.

### 4c. Qwen Code and Qwen Code Desktop

Both read `~/.qwen/settings.json` (Windows: `%USERPROFILE%\.qwen\settings.json`):

```json
{
  "mcpServers": {
    "reimdall": {
      "httpUrl": "https://<host>:8443/mcp",
      "headers": { "Authorization": "Bearer ${REIMDALL_TOKEN}" },
      "timeout": 60000,
      "trust": true
    }
  }
}
```

- `httpUrl`, not `url`: in Qwen Code `url` means the deprecated HTTP+SSE transport.
- `trust: true` allows the tools without prompting (REImdall only reads).
- Equivalent with the CLI: `qwen mcp add --transport http --scope user --trust reimdall https://<host>:8443/mcp --header 'Authorization: Bearer ${REIMDALL_TOKEN}'`.
- An entry with `--scope project` must be approved with `qwen mcp approve reimdall`, again after every token change.
- According to the Qwen docs, Qwen Code connects to no MCP server in an untrusted folder.

Check: `qwen mcp list` shows `reimdall … Connected`. Qwen Code Desktop needs no further setup.

### Troubleshooting

| Symptom | Cause and remedy |
|---|---|
| `self-signed certificate`, `UNABLE_TO_VERIFY_LEAF_SIGNATURE`, "unable to verify the first certificate"; Claude Code shows nothing in the session, Qwen Code shows "Disconnected" | `NODE_EXTRA_CA_CERTS` missing or pointing to another certificate. After setting it, open a new terminal or restart the program; on Linux use a login shell. Claude Desktop Code tab: entry in `~/.claude/settings.json` (section 4b) |
| certificate error despite `NODE_EXTRA_CA_CERTS`, name mismatch | The address is not in the certificate. It contains the host name, `localhost` and the IP addresses present at first start (`openssl x509 -in /opt/reimdall/data/cert.crt -noout -ext subjectAltName`). Remedy: own certificate in `web.cert`/`web.key`, or delete `data/cert.*` and restart REImdall |
| `HTTP 401`, "Server rejected the configured Authorization header" | wrong token, or `REIMDALL_TOKEN` not set for the client |
| no connection | service down or port 8443 blocked by the firewall (REImdall listens on `web.listen`, default `0.0.0.0`) |
| Claude Desktop Code tab: no reimdall tool | server not in the folder's `.mcp.json`, or session without a folder |
| "Pending approval" | project server not yet approved (Claude: confirm at start; Qwen: `qwen mcp approve`) |
| connected, but only `status_abrufen` works | no version package for this REI3 version |
| fewer tools than expected | token has only profile `betrieb` or `review`; `begriff_suchen` is missing without the UI index |

### Usage notes

- REImdall speaks German. Questions may be asked in any language; the model calls the tools with German terms. The server instructions tell the model where to start; no separate `CLAUDE.md`/`QWEN.md` is needed.
- Good first questions: "How is the REI3 instance doing?" (→ `gesundheit_pruefen`) or "What changed in the Builder?" (→ `aenderungen`).

### Tested versions

| Client | Linux | Windows 11 Pro (26200) |
|---|---|---|
| Claude Code 2.1.352 (protocol 2026-07-28) | 2026-12-18 | 2026-12-18 |
| Claude Desktop 19.28495.1, Code tab | – | 2026-12-19 |
| Qwen Code 0.29.8 (protocol 2025-11-25) | 2026-12-10 | 2026-12-18 (Node 26) |
| Qwen Code Desktop 0.30.3 | – | 2026-12-18 |

Not tested verbatim: the Windows `scp` line in step 1 (the path without SSH was checked) and `qwen mcp add --scope user` (checked with `--scope project`).
