import { useEffect, useState } from 'preact/hooks'
import * as api from './api'
import type { Net, Peer } from './api'
import { errText } from './util'

// The Wi-Fi tab: the networks the speaker knows, adding one (docs/wifi-setup.md).

export function WifiTab({ peer, base }: { peer: Peer; base: string }) {
  const [nets, setNets] = useState<Net[] | null>(null)
  const [cur, setCur] = useState('')
  const [err, setErr] = useState('')
  const [msg, setMsg] = useState('')
  const [ssid, setSsid] = useState('')
  const [psk, setPsk] = useState('')
  const [hidden, setHidden] = useState(false)
  const [prio, setPrio] = useState(0)

  async function load() {
    try {
      const w = await api.wifi(peer.id, base)
      setNets(w.networks)
      setCur(w.current)
    } catch (e: any) {
      setErr(errText(e))
    }
  }
  useEffect(() => {
    load()
  }, [peer.id])

  async function add(e: Event) {
    e.preventDefault()
    setErr('')
    setMsg('')
    try {
      await api.wifiAdd(peer.id, base, { ssid, psk, hidden, priority: prio })
      setMsg(`“${ssid}” saved. It is used when the current network drops or after a reboot; the connection in use is not touched.`)
      setSsid('')
      setPsk('')
      load()
    } catch (x: any) {
      setErr(errText(x))
    }
  }

  return (
    <div class="cols">
      <section class="card">
        <h3>Saved networks</h3>
        {!nets && !err && <p class="muted">…</p>}
        {nets && (
          <table class="nets">
            <thead>
              <tr>
                <th>Network</th>
                <th>Security</th>
                <th>Priority</th>
              </tr>
            </thead>
            <tbody>
              {nets.map((n) => (
                <tr>
                  <td>
                    {n.ssid} {n.ssid === cur && <span class="badge ok-badge">connected</span>}
                    {n.disabled && <span class="muted small"> (disabled)</span>}
                    {n.hidden && <span class="muted small"> (hidden)</span>}
                  </td>
                  <td>{n.security}</td>
                  <td>{n.priority}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
        <p class="muted small">
          Changing or removing a network is done in setup mode (hold the voice key 5 s with the mic muted): there losing the connection is expected.
        </p>
      </section>
      <form class="card login" onSubmit={add}>
        <h3>Add a network</h3>
        <label>
          Name (SSID)
          <input value={ssid} onInput={(e) => setSsid(e.currentTarget.value)} required />
        </label>
        <label>
          Password (empty for an open network)
          <input type="password" value={psk} onInput={(e) => setPsk(e.currentTarget.value)} autocomplete="new-password" />
        </label>
        <label>
          Priority
          <input type="number" value={prio} onInput={(e) => setPrio(Number(e.currentTarget.value))} />
        </label>
        <label class="inline">
          <input type="checkbox" checked={hidden} onChange={(e) => setHidden(e.currentTarget.checked)} /> Hidden network
        </label>
        {err && <p class="err">{err}</p>}
        {msg && <p class="ok">{msg}</p>}
        <button type="submit">Add</button>
      </form>
    </div>
  )
}
