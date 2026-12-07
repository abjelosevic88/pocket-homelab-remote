-- Saved commands: a shell command a person keeps on one of their computers
-- and runs from here over SSH with the computer's own sign-in (Machines →
-- Commands), or from another Pocket app linked with remote:run (a Smart
-- button press in Pocket Devices). Only saved commands run that way.
CREATE TABLE commands (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  user_id     INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  machine_id  INTEGER NOT NULL,
  name        TEXT NOT NULL,
  command     TEXT NOT NULL,
  timeout_s   INTEGER NOT NULL DEFAULT 60,
  sort        INTEGER NOT NULL DEFAULT 0,
  last_run_at TEXT NOT NULL DEFAULT '',
  last_ok     INTEGER NOT NULL DEFAULT 0,
  last_exit   INTEGER NOT NULL DEFAULT 0,
  last_output TEXT NOT NULL DEFAULT '',
  last_by     TEXT NOT NULL DEFAULT '',
  created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
  updated_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);
CREATE INDEX commands_user_machine ON commands (user_id, machine_id);
