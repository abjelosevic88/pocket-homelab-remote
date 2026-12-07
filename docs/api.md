# API

JSON over HTTP under `/api/v1`. Authenticate with the session cookie, a personal token (`Authorization: Bearer prm_…`, Settings → API tokens), a Pocket Core token, or a Pocket Core link token (`pcx_…`, only the routes of its scope). Everything is per person: other people's ids answer 404. Passwords and keys are write-only: they are never returned.

## Computers

| | |
|---|---|
| `GET /machines` | Your computers with `status` (`online`/`offline`/`unknown`, latency, why, and `ways`: each way in on its own), `available_ways` (the ways in to offer now: switched on, and not refused by a computer that answers), `tailnet`, `live` (sessions open now), `has_password`, `has_key` |
| `POST /machines` | Add one (below) |
| `GET/PUT/DELETE /machines/{id}` | One computer; PUT takes any subset of the fields |
| `POST /machines/{id}/check` | Check it now |
| `POST /machines/{id}/wake` | Send the Wake-on-LAN signal; it is then looked for every 5 s for two minutes |
| `POST /machines/{id}/trust-again` | Forget its SSH identity (after a reinstall) |
| `GET /commands?machine_id=` | Saved commands (all, or one computer's) with their last run (`last_run_at`, `last_ok`, `last_exit`, `last_output` (4 KiB), `last_by`) |
| `POST /commands` | Save one: `machine_id`, `name` (≤ 80), `command` (≤ 4000, run in the sign-in user's shell), `timeout_s` (1..3600, default 60) |
| `PUT/DELETE /commands/{id}` | Change (`name`, `command`, `timeout_s`, `sort`; it stays on its computer) or delete one |
| `POST /commands/{id}/run` | Run it over SSH: `{"wait_ms"}` (0..60000, default 30000) → `{ok, done, exit, output, took_ms, message}`. A run lives on to its time limit whoever started it; `done: false` = still running when the wait ended (its outcome lands on the command). The same command never runs twice at once. Event `remote.command_run` |
| `GET /tailnet` | Devices on the box's tailnet (admins) |

```json
{"name": "MacBook Pro", "kind": "mac", "host": "macbook-pro", "protocol": "vnc", "port": 0,
 "username": "me", "password": "…", "private_key": "", "domain": "",
 "mac_address": "a4:83:e7:12:9c:01", "wol_broadcast": "", "files_enabled": true, "ssh_port": 22,
 "options": {"color_depth": 24, "read_only": false, "rdp_security": "any", "ignore_cert": true, "resize": true, "audio": false,
             "font_size": 12, "color_scheme": "gray-black", "swap_red_blue": false, "remote_cursor": false},
 "notes": "", "favorite": true}
```

A computer has **ways in**: `desktop_enabled` (its screen, with `protocol` `vnc` = Screen Sharing or `rdp` = Remote Desktop, on `port`) and `terminal_enabled` (a shell over SSH on `ssh_port`, the same sign-in as files). At least one is on. `kind` is `mac`, `windows`, `linux` or `other`. `port: 0` = the usual one. An older client sending `protocol: ssh` gets the terminal way in. `clear_password: true` / `clear_key: true` remove the saved ones.

## Computers anywhere (Pocket Wave)

| | |
|---|---|
| `POST /api/v1/agents/pair-link` | A one-time link (10 min) for Pocket Wave, made by Pocket Core for the signed-in person: `{url, address, expires_at}`. `409` with `code` `no_core`, `remote_off`, `app_off` or `old_core` says what is missing. |
| `GET /api/v1/agent/link` (WebSocket, subprotocol `pocket-agent.v1`) | The agent's link, reached only through Pocket Core's relay with an agent token (`scope: agent`). The first agent connection adds its computer (`agent_id` set on the machine, `agent` in its JSON). |

Over the link (internal/agentlink): many byte streams with flow control. Pocket Remote opens `{"kind":"ssh","password":…}` (the agent's own SSH server, one-time password: terminal and files) or `{"kind":"tcp","port":5900}` (Screen Sharing). guacd reaches a stream through a one-shot port on `AGENT_BRIDGE_LISTEN` (default 127.0.0.1) that it dials as `AGENT_BRIDGE_HOST`. Deleting the computer tells the agent to unpair.

## Sessions

| | |
|---|---|
| `POST /machines/{id}/connect` `{"way": "desktop"\|"terminal", "pin": "…"}` | A one-time ticket for the tunnel (60 s) for that way in (`""` = the first one on). `{"need_pin": true}` when your connect PIN is asked |
| `GET /tunnel?ticket=…&width&height&dpi&timezone` | The WebSocket tunnel (Guacamole protocol, subprotocol `guacamole`); needs the normal sign-in too. A terminal outlives its tunnel: when the tunnel drops without Guacamole's `disconnect` (an app in the background, a lost network), the shell is held for 15 minutes and the same person's next terminal tunnel to that computer takes it back (screen, scrollback and the half-typed line); `disconnect` ends it |
| `GET /sessions?machine&limit&offset` | The log, newest first: `{items, total, live}` |
| `GET /sessions/live` | Sessions open right now; `held: true` for a terminal waiting to be taken back |
| `POST /sessions/{id}/end` | End one of your open sessions, from any device |
| `GET /overview` | Online count, this week and 30 days, recent sessions, what is open, whether guacd answers |

## Files

| | |
|---|---|
| `GET /machines/{id}/files?path=` | A folder over SFTP (`""` = the home folder): `{path, parent, home, entries}` |
| `GET /machines/{id}/files/download?path=&inline=1` | One file |
| `POST /machines/{id}/files/upload?path=` | Multipart field `file` (several allowed); an existing name gets " (2)" |
| `POST /machines/{id}/files/save` `{"path"}` | Copy into your Pocket Files (`<folder>/<machine>/`) |
| `GET /transfers` | Files moved, newest first |

## Pocket Core link scopes

| Scope | Routes |
|---|---|
| `remote:read` | `GET /overview`, `GET /machines`, `GET /machines/{id}`, `GET /sessions`, `POST /machines/{id}/check` |
| `remote:wake` | `POST /machines/{id}/wake` |
| `remote:run` | `GET /commands` (id, name, computer, last run time and ok: never the text or output), `POST /commands/{id}/run` (no `output` in the answer) |

No link reaches a session, the tunnel, files or settings, and none can save, change or read a command: `remote:run` runs only what you saved.

## Events

`remote.session_started`, `remote.session_ended`, `remote.machine_woken`, `remote.file_saved` (each with `user_email`).

## Account, settings, data

`/auth/*`, `/settings` (`pin` + `pin_current` to set or change the connect PIN, `pin_clear`), `/users`, `/tokens`, `/backup` (admins), `/export.json`, `/export.csv` (sessions), `/import` — as in every Pocket app.

Pocket Move can copy your computers, sessions and transfers out and bring them in (`GET /pocket/portable`; link scopes `move:export` / `move:import`). Passwords and private keys stay behind: they are set again on the new box.
