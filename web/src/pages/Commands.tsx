// /commands — shell commands saved on your computers: run one here, or from a Smart button (Pocket Devices, remote:run).
import React, { useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import { api, V1 } from '../lib/api'
import { ago } from '../lib/format'
import type { CommandResult, SavedCommand } from '../lib/types'
import { Icon } from '../components/icons'
import { useMachines } from '../components/Layout'
import { Select } from '../components/Select'
import { Confirm, Empty, Field, Loading, Modal, Spinner, errMsg, useAsync, useToast } from '../components/ui'

const BY: Record<string, string> = { remote: 'here', devices: 'Pocket Devices' }

export default function Commands() {
  const [sp, setSp] = useSearchParams()
  const { machines } = useMachines()
  const { toast } = useToast()
  const machine = sp.get('machine') || ''
  const { data, reload } = useAsync(() => api.get<SavedCommand[]>(`${V1}/commands${machine ? `?machine_id=${machine}` : ''}`), [machine])
  const [edit, setEdit] = useState<SavedCommand | 'new' | null>(null)
  const [del, setDel] = useState<SavedCommand | null>(null)
  const [running, setRunning] = useState<number | null>(null)
  const [result, setResult] = useState<{ c: SavedCommand; r: CommandResult } | null>(null)
  const sshMachines = (machines || []).filter(m => m.agent_id || m.has_password || m.has_key)

  const run = async (c: SavedCommand) => {
    setRunning(c.id)
    try {
      const r = await api.post<CommandResult>(`${V1}/commands/${c.id}/run`, { wait_ms: 30000 })
      setResult({ c, r })
      reload()
    } catch (e) { toast(errMsg(e), 'err') } finally { setRunning(null) }
  }
  const remove = async (c: SavedCommand) => {
    try { await api.del(`${V1}/commands/${c.id}`); toast('Command deleted'); reload() } catch (e) { toast(errMsg(e), 'err') }
    setDel(null)
  }

  const groups: [string, SavedCommand[]][] = []
  for (const c of data || []) {
    const last = groups[groups.length - 1]
    if (last && last[0] === c.machine_name) last[1].push(c); else groups.push([c.machine_name, [c]])
  }
  return (
    <div className="page">
      <div className="page-head">
        <div className="grow"><h2>Commands</h2><p className="muted">Shell commands saved on your computers. Run one from here, or from a Smart button press in Pocket Devices (it can only run what is saved here, and never sees the text or the output).</p></div>
        <button type="button" className="btn primary" onClick={() => setEdit('new')} disabled={!sshMachines.length} title={sshMachines.length ? '' : 'Add a computer with an SSH sign-in first'}><Icon name="plus" size={15} />New command</button>
      </div>
      <div className="row wrap mb">
        <span className="grow" />
        <Select ariaLabel="Computer" value={machine} onChange={v => { const n = new URLSearchParams(sp); if (v) n.set('machine', v); else n.delete('machine'); setSp(n, { replace: true }) }}
          options={[{ value: '', label: 'All computers' }, ...(machines || []).map(m => ({ value: String(m.id), label: m.name }))]} />
      </div>
      {!data ? <Loading /> : data.length === 0 ? <Empty icon="terminal" title="No commands yet">Save one, like <code>sudo systemctl restart jellyfin</code> or <code>~/bin/backup.sh</code>, and run it with one tap.</Empty> :
        groups.map(([name, list]) => (
          <section key={name} className="sess-day">
            <h4 className="sess-h">{name || 'A computer that is gone'}</h4>
            <div className="sess-list">
              {list.map(c => (
                <div key={c.id} className="sess-row">
                  <Icon name="terminal" size={16} className="muted" />
                  <div className="grow sess-main">
                    <div className="ellipsis"><b>{c.name}</b></div>
                    <div className="muted small ellipsis mono" title={c.command}>{c.command}</div>
                    {c.last_run_at && <div className="small ellipsis"><span className={c.last_ok ? 'ok-text' : 'danger-text'}>{c.last_ok ? 'worked' : c.last_exit > 0 ? `exit ${c.last_exit}` : 'failed'}</span> <span className="muted">· {ago(c.last_run_at)}{c.last_by && c.last_by !== 'remote' ? ` from ${BY[c.last_by] || c.last_by}` : ''}</span>
                      {c.last_output && <button type="button" className="btn sm ghost" onClick={() => setResult({ c, r: { ok: c.last_ok, done: true, exit: c.last_exit, output: c.last_output, took_ms: 0, message: `Last run ${ago(c.last_run_at)}` } })}>Output</button>}</div>}
                  </div>
                  <button type="button" className="btn sm" onClick={() => run(c)} disabled={running !== null}>{running === c.id ? <Spinner /> : <Icon name="play" size={14} />}Run</button>
                  <button type="button" className="btn sm ghost icon-only" aria-label={`Edit ${c.name}`} onClick={() => setEdit(c)}><Icon name="edit" size={14} /></button>
                  <button type="button" className="btn sm ghost icon-only danger-text" aria-label={`Delete ${c.name}`} onClick={() => setDel(c)}><Icon name="trash" size={14} /></button>
                </div>
              ))}
            </div>
          </section>
        ))}
      {edit && <CommandModal command={edit === 'new' ? undefined : edit} machine={machine} onClose={() => setEdit(null)} onSaved={() => { setEdit(null); reload() }} />}
      {del && <Confirm title={`Delete ${del.name}?`} message="A Smart button that runs it shows a failure until you pick another command." confirmLabel="Delete" onConfirm={() => remove(del)} onCancel={() => setDel(null)} />}
      {result && <Modal title={result.c.name} onClose={() => setResult(null)} footer={<button type="button" className="btn" onClick={() => setResult(null)}>Close</button>}>
        <p className={result.r.ok ? 'ok-text' : 'danger-text'}>{result.r.message}{result.r.took_ms > 0 && <span className="muted"> · {(result.r.took_ms / 1000).toFixed(1)} s</span>}</p>
        {result.r.output ? <pre className="cmd-output">{result.r.output}</pre> : result.r.done && <p className="muted small">No output.</p>}
        {!result.r.done && <p className="muted small">It goes on running; its outcome shows on the list when it ends.</p>}
      </Modal>}
    </div>
  )
}

function CommandModal({ command, machine, onClose, onSaved }: { command?: SavedCommand; machine: string; onClose: () => void; onSaved: () => void }) {
  const { machines } = useMachines()
  const { toast } = useToast()
  const options = (machines || []).filter(m => m.agent_id || m.has_password || m.has_key).map(m => ({ value: String(m.id), label: m.name }))
  const [f, setF] = useState({ machine_id: String(command?.machine_id || machine || options[0]?.value || ''), name: command?.name || '', command: command?.command || '', timeout_s: String(command?.timeout_s || 60) })
  const [busy, setBusy] = useState(false)
  const save = async (e: React.FormEvent) => {
    e.preventDefault()
    setBusy(true)
    const body = { machine_id: Number(f.machine_id), name: f.name, command: f.command, timeout_s: Number(f.timeout_s) || 60 }
    try {
      if (command) await api.put(`${V1}/commands/${command.id}`, body); else await api.post(`${V1}/commands`, body)
      toast(command ? 'Command saved' : 'Command added')
      onSaved()
    } catch (err) { toast(errMsg(err), 'err') } finally { setBusy(false) }
  }
  return (
    <Modal title={command ? 'Edit command' : 'New command'} onClose={onClose}
      footer={<><button type="button" className="btn" onClick={onClose}>Cancel</button><button type="submit" form="cmd-form" className="btn primary" disabled={busy}>{busy && <Spinner />}Save</button></>}>
      <form id="cmd-form" onSubmit={save} className="stack">
        <Field label="Computer" help={command ? 'A saved command stays on its computer.' : 'It runs there over SSH with the computer’s own sign-in.'}>
          <Select ariaLabel="Computer" value={f.machine_id} onChange={v => setF({ ...f, machine_id: v })} options={options} disabled={!!command} />
        </Field>
        <Field label="Name" help="What a Smart button and the list show."><input value={f.name} onChange={e => setF({ ...f, name: e.target.value })} placeholder="Restart Jellyfin" maxLength={80} required autoFocus /></Field>
        <Field label="Command" help="Runs in the sign-in user's shell, like a line typed in its terminal. Nothing asks for input, so sudo works only without a password prompt.">
          <textarea className="mono" rows={4} value={f.command} onChange={e => setF({ ...f, command: e.target.value })} placeholder="docker restart jellyfin" required spellCheck={false} />
        </Field>
        <Field label="Time limit (seconds)" help="Stopped if it is still running then. 1 to 3600."><input type="number" min={1} max={3600} value={f.timeout_s} onChange={e => setF({ ...f, timeout_s: e.target.value })} /></Field>
      </form>
    </Modal>
  )
}
