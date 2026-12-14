import { useEffect, useState } from "react"
import ConfirmDialog from "../common/ConfirmDialog"
import { Input } from "@/components/ui/input"
import { Button } from "@/components/ui/button"
import { getActiveWindowId } from "../ProfileSwitcher"
import { authedFetch } from "@/api/client"

type Profile = { name: string; displayName: string; overrideCount: number; credentialCount: number }
type Cred = { provider: string; label: string; masked: string; kind: string }
type Identity = { git_name: string; git_email: string; git_ssh_key: string; claude_config_dir: string }

// NOTE: this list must stay in sync with auth.Providers (internal/auth/providers.go),
// which the server serializes via GET /api/profiles/{name}/auth. It is currently
// hardcoded and already omits aihubmix and runinfra, both of which the server
// accepts (PUT /api/profiles/{name}/auth/{provider} validates via auth.FindProvider).
// Adding a provider to auth.Providers does NOT make it selectable here — update
// both. Deriving the options from the API would remove this drift.
const PROVIDERS = ["openai","anthropic","google","opencode","openrouter","zai","deepseek","alibaba","minimax","moonshot","copilot","orcarouter","chutes","deepinfra","nvidia","alibaba-coding","zai-coding","requesty","grok","groq","novita-ai","ollama-cloud","lmstudio","cloudflare-workers","cloudflare-gateway","codex","opencode-go"] as const

export default function ProfilesManager() {
  const [profiles, setProfiles] = useState<Profile[]>([])
  const [active, setActive] = useState<string>("")
  const [loading, setLoading] = useState(true)
  const [newName, setNewName] = useState("")
  const [error, setError] = useState<string | null>(null)
  const [expanded, setExpanded] = useState<string | null>(null)
  const [eff, setEff] = useState<any>(null)
  const [creds, setCreds] = useState<Cred[]>([])
  const [credProvider, setCredProvider] = useState<string>("openai")
  const [credKey, setCredKey] = useState("")
  // Null until loaded: the form stays hidden so a failed GET can never save blanks over the stored values.
  const [identity, setIdentity] = useState<Identity | null>(null)
  // Destructive and irreversible (credentials live in auth.profiles.json), so
  // both actions are gated by a rendered confirm. Native `confirm()` silently
  // returns false in the Wails/WKWebView desktop webview, which made them
  // unreachable there.
  const [pendingDelete, setPendingDelete] = useState<Profile | null>(null)
  const [pendingKeyDelete, setPendingKeyDelete] = useState<{ name: string; provider: string } | null>(null)
  // Seeded with the current name when the rename button is pressed.
  const [pendingRename, setPendingRename] = useState<{ oldName: string; value: string } | null>(null)
  const windowId = getActiveWindowId()

  const refresh = async () => {
    setLoading(true)
    try {
      const [pRes, wRes] = await Promise.all([
        authedFetch("/api/profiles"),
        authedFetch(`/api/window/${encodeURIComponent(windowId)}/activeProfile`).catch(() => null as Response | null),
      ])
      if (!pRes.ok) { const t = await pRes.text().catch(() => pRes.statusText); setError(t); return }
      const pData = await pRes.json().catch(() => ({} as any))
      const wData = wRes && wRes.ok ? await wRes.json().catch(() => ({ activeProfile: "" } as any)) : { activeProfile: "" }
      setProfiles(pData.profiles || [])
      setActive(wData.activeProfile || wData.effectiveProfile || "")
    } catch (e) {
      setError(String(e))
    } finally { setLoading(false) }
  }
  useEffect(()=>{ refresh() }, [])

  const loadDetail = async (name: string) => {
    if (expanded === name) { setExpanded(null); return }
    setExpanded(name)
    setEff(null); setCreds([]); setIdentity(null)
    try {
      const [eRes, cRes] = await Promise.all([
        authedFetch(`/api/profiles/${encodeURIComponent(name)}/effective`).then(r=>r.json()),
        authedFetch(`/api/profiles/${encodeURIComponent(name)}/auth`).then(r=>r.json()),
      ])
      setEff(eRes)
      setCreds(cRes.credentials || [])
      const iRes = await authedFetch(`/api/profiles/${encodeURIComponent(name)}/identity`)
      if (!iRes.ok) { setError(await iRes.text() || `Failed to load the account for "${name}"`); return }
      const d = await iRes.json()
      setIdentity({ git_name: d.git_name ?? "", git_email: d.git_email ?? "", git_ssh_key: d.git_ssh_key ?? "", claude_config_dir: d.claude_config_dir ?? "" })
    } catch {}
  }
  // Empty strings clear the stored values on the server. Refreshes the list
  // afterwards so the override counts reflect the saved identity.
  const saveIdentity = async (name: string) => {
    if (!identity) return
    setError(null)
    const res = await authedFetch(`/api/profiles/${encodeURIComponent(name)}/identity`, { method:"PUT", headers:{"Content-Type":"application/json"}, body: JSON.stringify(identity) })
    if (!res.ok) { const t = await res.text(); setError(t || `Failed to save the account for "${name}"`); return }
    await refresh()
  }

  const create = async () => {
    const name = newName.trim().toLowerCase()
    if (!name) return
    if (!/^[a-z0-9_-]{1,32}$/.test(name)) { setError("name must match [a-z0-9_-]{1,32}"); return }
    setError(null)
    const res = await authedFetch("/api/profiles", { method:"POST", headers:{"Content-Type":"application/json"}, body: JSON.stringify({ name }) })
    if (!res.ok) { const t = await res.text(); setError(t); return }
    setNewName("")
    refresh()
  }
  // Runs only from the rename dialog. Throws on failure (and on an invalid
  // name) so the dialog keeps the user in place with the reason, instead of
  // the native prompt() vanishing with the input still wrong.
  const rename = async (oldName: string, nextName: string) => {
    const nn = nextName.trim().toLowerCase()
    if (!nn) throw new Error("Enter a name")
    if (!/^[a-z0-9_-]{1,32}$/.test(nn)) throw new Error("name must match [a-z0-9_-]{1,32}")
    const res = await authedFetch(`/api/profiles/${encodeURIComponent(oldName)}/rename`, { method:"POST", headers:{"Content-Type":"application/json"}, body: JSON.stringify({newName: nn})})
    if (!res.ok) { const t=await res.text(); throw new Error(t || `Failed to rename "${oldName}"`) }
    setError(null)
    await refresh()
  }
  // Wired to the rename dialog's confirm button and its Enter key. Throws so
  // a rejected rename keeps the dialog open with the reason.
  const confirmRename = async () => {
    if (!pendingRename) return
    if (pendingRename.value.trim().toLowerCase() === pendingRename.oldName) {
      setPendingRename(null)
      return
    }
    await rename(pendingRename.oldName, pendingRename.value)
    setPendingRename(null)
  }
  // Runs only from the delete confirm. Throws on failure so ConfirmDialog can
  // show the reason inline and stay open instead of the row just vanishing.
  const remove = async (profile: Profile) => {
    const name = profile.name
    if (active === name) throw new Error(`Cannot delete "${name}" — it is active in this window. Switch to Default first.`)
    const res = await authedFetch(`/api/profiles/${encodeURIComponent(name)}`, { method:"DELETE" })
    if (!res.ok) {
      const t=await res.text()
      throw new Error(t.includes("active") ? `Cannot delete "${name}" — switch to Default first.` : (t || `Failed to delete "${name}"`))
    }
    setError(null)
    await refresh()
  }
  const setActiveProfile = async (name:string) => {
    const res = await authedFetch(`/api/window/${encodeURIComponent(windowId)}/activeProfile`, { method:"PUT", headers:{"Content-Type":"application/json"}, body: JSON.stringify({profile: name})})
    if (!res.ok) { const t=await res.text(); setError(t); return }
    setActive(name)
  }
  const saveKey = async (name: string) => {
    if (!credKey.trim()) { setError("apiKey required"); return }
    const res = await authedFetch(`/api/profiles/${encodeURIComponent(name)}/auth/${encodeURIComponent(credProvider)}`, { method:"PUT", headers:{"Content-Type":"application/json"}, body: JSON.stringify({apiKey: credKey.trim()})})
    if (!res.ok) { const t=await res.text(); setError(t); return }
    setCredKey("")
    const cRes = await authedFetch(`/api/profiles/${encodeURIComponent(name)}/auth`).then(r=>r.json())
    setCreds(cRes.credentials || [])
    refresh()
  }
  // Runs only from the key-removal confirm; throws on failure (see remove).
  const deleteKey = async (name: string, provider: string) => {
    const res = await authedFetch(`/api/profiles/${encodeURIComponent(name)}/auth/${encodeURIComponent(provider)}`, { method:"DELETE" })
    if (!res.ok) { const t=await res.text(); throw new Error(t || `Failed to remove the ${provider} key`) }
    const cRes = await authedFetch(`/api/profiles/${encodeURIComponent(name)}/auth`).then(r=>r.json())
    setCreds(cRes.credentials || [])
    await refresh()
  }
  const resetField = async (name: string, field: string) => {
    const res = await authedFetch(`/api/profiles/${encodeURIComponent(name)}/overrides/${encodeURIComponent(field)}`, { method:"DELETE" })
    if (!res.ok) { const t=await res.text(); setError(t); return }
    const eRes = await authedFetch(`/api/profiles/${encodeURIComponent(name)}/effective`).then(r=>r.json())
    setEff(eRes)
    refresh()
  }

  if (loading) return <div className="p-6 text-sm text-muted-foreground">Loading profiles…</div>
  return (
    <div className="p-6 space-y-6 max-w-3xl">
      <div>
        <h2 className="text-lg font-semibold">Profiles</h2>
        <p className="text-sm text-muted-foreground">Sparse overlays over the base config. Default = base alone. Per-window active profile hot-swaps on next turn. Sidecar <code className="bg-muted px-1 rounded">auth.profiles.json</code> keeps opencode compat. Alias: <code className="bg-muted px-1 rounded">OCODE_PROFILE=work ocode</code> or <code className="bg-muted px-1 rounded">ocode --profile work</code></p>
      </div>

      {error && <div className="rounded bg-red-900/30 border border-red-700 p-3 text-sm text-red-300">{error}</div>}

      <div className="flex gap-2">
        <input value={newName} onChange={e=>setNewName(e.target.value)} placeholder="new profile name (a-z0-9_-)" className="flex-1 rounded bg-muted border border-border px-3 py-2 text-sm" />
        <button onClick={create} className="rounded bg-primary text-primary-foreground px-4 py-2 text-sm font-medium hover:bg-muted">+ New</button>
        <button onClick={refresh} className="rounded border border-border px-3 py-2 text-sm">Refresh</button>
      </div>

      <div className="space-y-2">
        <div className={`flex items-center justify-between rounded border p-3 ${active===""?"border-primary bg-muted":"border-border bg-muted/50"}`}>
          <div>
            <div className="font-medium text-sm">Default (base)</div>
            <div className="text-xs text-muted-foreground">No profile — inherits base config only</div>
          </div>
          <button onClick={()=>setActiveProfile("")} className={`rounded px-3 py-1 text-xs ${active==="" ? "bg-primary text-primary-foreground":"border border-border hover:bg-accent hover:text-accent-foreground"}`}>{active===""?"✓ Active":"Activate"}</button>
        </div>
        {profiles.map(p=>(
          <div key={p.name} className={`rounded border ${active===p.name?"border-primary bg-muted":"border-border bg-muted/50"}`}>
            <div className="flex items-center justify-between p-3">
              <div className="min-w-0">
                <div className="flex items-center gap-2">
                  <button onClick={()=>loadDetail(p.name)} className="font-mono text-sm font-medium hover:underline">{p.name} {expanded===p.name?"▾":"▸"}</button>
                  {p.overrideCount>0 ? <span className="text-xs text-amber-300">● overridden •{p.overrideCount}</span> : <span className="text-xs text-muted-foreground">inherited</span>}
                  {p.credentialCount>0 ? <span className="text-xs text-muted-foreground">keys •••• ({p.credentialCount})</span> : null}
                  {active===p.name && <span className="text-xs bg-primary text-primary-foreground px-2 py-0.5 rounded">active</span>}
                </div>
                {p.displayName && <div className="text-xs text-muted-foreground">{p.displayName}</div>}
              </div>
              <div className="flex gap-1 shrink-0">
                <button onClick={()=>setActiveProfile(p.name)} className={`rounded px-2 py-1 text-xs ${active===p.name?"bg-primary text-primary-foreground":"border border-border hover:bg-accent hover:text-accent-foreground"}`}>{active===p.name?"✓":"Activate"}</button>
                <button onClick={()=>setPendingRename({ oldName: p.name, value: p.name })} className="rounded border border-border px-2 py-1 text-xs hover:bg-accent hover:text-accent-foreground">Rename</button>
                <button onClick={()=>setPendingDelete(p)} className="rounded border border-red-700 text-red-300 px-2 py-1 text-xs hover:bg-red-900/30">Delete</button>
              </div>
            </div>
            {expanded===p.name && (
              <div className="border-t border-border p-3 space-y-4 bg-card/30">
                {/* Git & Claude Code account */}
                {identity && (
                  <div className="space-y-2">
                    <div className="text-xs font-semibold uppercase tracking-wide text-muted-foreground">Git &amp; Claude Code account</div>
                    <div className="grid grid-cols-2 gap-2">
                      <label className="space-y-1 text-xs">
                        <span>Git user name</span>
                        <Input className="h-8 text-xs" value={identity.git_name} onChange={e=>setIdentity({ ...identity, git_name: e.target.value })} />
                      </label>
                      <label className="space-y-1 text-xs">
                        <span>Git email</span>
                        <Input className="h-8 text-xs" value={identity.git_email} onChange={e=>setIdentity({ ...identity, git_email: e.target.value })} />
                      </label>
                      <label className="space-y-1 text-xs">
                        <span>SSH private key path</span>
                        <Input className="h-8 text-xs" placeholder="~/.ssh/id_ed25519_work" value={identity.git_ssh_key} onChange={e=>setIdentity({ ...identity, git_ssh_key: e.target.value })} />
                      </label>
                      <label className="space-y-1 text-xs">
                        <span>Claude Code config folder</span>
                        <Input className="h-8 text-xs" placeholder="~/.claude-work" value={identity.claude_config_dir} onChange={e=>setIdentity({ ...identity, claude_config_dir: e.target.value })} />
                      </label>
                    </div>
                    <p className="text-xs text-muted-foreground">{"Sign in once: CLAUDE_CONFIG_DIR=<folder> claude, then /login"}</p>
                    <div className="flex items-center justify-between gap-2">
                      <p className="text-xs text-muted-foreground">Applies to projects bound to this profile. Empty clears a field.</p>
                      <Button size="sm" onClick={()=>saveIdentity(p.name)} className="h-8 text-xs shrink-0">Save account</Button>
                    </div>
                  </div>
                )}
                {/* Credentials */}
                <div>
                  <div className="text-xs font-semibold uppercase tracking-wide text-muted-foreground mb-2">API keys for this profile (stored in auth.profiles.json, never in auth.json)</div>
                  {creds.length===0 ? <div className="text-xs text-muted-foreground mb-2">No keys yet — add one below. Unset providers inherit base auth.json / env.</div> : (
                    <div className="space-y-1 mb-2">
                      {creds.map(c=>(
                        <div key={c.provider} className="flex items-center justify-between rounded bg-muted px-2 py-1 text-xs">
                          <span className="font-mono">{c.provider}</span>
                          <span className="text-muted-foreground">{c.masked} ({c.kind})</span>
                          <button onClick={()=>setPendingKeyDelete({ name: p.name, provider: c.provider })} className="rounded border border-red-700 px-2 py-0.5 text-red-300 hover:bg-red-900/30">Remove</button>
                        </div>
                      ))}
                    </div>
                  )}
                  <div className="flex gap-2">
                    <select value={credProvider} onChange={e=>setCredProvider(e.target.value)} className="rounded bg-muted border border-border px-2 py-1 text-xs">
                      {PROVIDERS.map(id=> <option key={id} value={id}>{id}</option>)}
                    </select>
                    <input value={credKey} onChange={e=>setCredKey(e.target.value)} placeholder="sk-... (apiKey)" className="flex-1 rounded bg-muted border border-border px-2 py-1 text-xs" type="password" />
                    <button onClick={()=>saveKey(p.name)} className="rounded bg-primary text-primary-foreground px-3 py-1 text-xs">Save key</button>
                  </div>
                </div>
                {/* Effective diff */}
                {eff && (
                  <div>
                    <div className="text-xs font-semibold uppercase tracking-wide text-muted-foreground mb-2">Overrides (sparse) — click Reset to inherit base</div>
                    {eff.delta && Object.keys(eff.delta).filter(k=>eff.delta[k]!=null && eff.delta[k]!==undefined && (Array.isArray(eff.delta[k]) ? eff.delta[k].length>0 : typeof eff.delta[k]==="object" ? Object.keys(eff.delta[k]).length>0 : true)).length===0 ? <div className="text-xs text-muted-foreground">No overrides — fully inherited.</div> : (
                      <div className="space-y-1">
                        {Object.entries(eff.delta || {}).map(([k,v])=>{
                          if (v==null) return null
                          if (typeof v==="object" && !Array.isArray(v) && Object.keys(v as any).length===0) return null
                          // provider map: show per-provider rows
                          if (k==="provider" && v && typeof v==="object") {
                            return Object.keys(v as any).map(pid=>(
                              <div key={`provider.${pid}`} className="flex items-center justify-between rounded bg-muted px-2 py-1 text-xs">
                                <span className="font-mono">provider.{pid}</span>
                                <span className="text-amber-300">● overridden</span>
                                <button onClick={()=>resetField(p.name, `provider.${pid}`)} className="rounded border border-border px-2 py-0.5 hover:bg-accent hover:text-accent-foreground">Reset to base</button>
                              </div>
                            ))
                          }
                          if (k==="mcp" && v && typeof v==="object") {
                            return Object.keys(v as any).map(mid=>(
                              <div key={`mcp.${mid}`} className="flex items-center justify-between rounded bg-muted px-2 py-1 text-xs">
                                <span className="font-mono">mcp.{mid}</span>
                                <span className="text-amber-300">● overridden</span>
                                <button onClick={()=>resetField(p.name, `mcp.${mid}`)} className="rounded border border-border px-2 py-0.5 hover:bg-accent hover:text-accent-foreground">Reset to base</button>
                              </div>
                            ))
                          }
                          return (
                            <div key={k} className="flex items-center justify-between rounded bg-muted px-2 py-1 text-xs">
                              <span className="font-mono">{k}</span>
                              <span className="text-amber-300">● overridden</span>
                              <button onClick={()=>resetField(p.name, k)} className="rounded border border-border px-2 py-0.5 hover:bg-accent hover:text-accent-foreground">Reset to base</button>
                            </div>
                          )
                        })}
                      </div>
                    )}
                    <div className="mt-2 text-xs text-muted-foreground">Effective preview: model=<span className="font-mono text-foreground">{eff.effective?.model || "(base)"}</span> — full JSON via <code>GET /api/profiles/{p.name}/effective</code></div>
                  </div>
                )}
              </div>
            )}
          </div>
        ))}
        {profiles.length===0 && <div className="text-sm text-muted-foreground">No profiles yet — create one above. Overrides stay sparse: unset fields inherit base.</div>}
      </div>

      <div className="rounded border border-border bg-muted/30 p-4 text-xs text-muted-foreground space-y-1">
        <div className="font-medium text-foreground">Behavior</div>
        <ul className="list-disc pl-5 space-y-1">
          <li>Switching profile hot-swaps on next turn (mid-stream turn finishes on old profile).</li>
          <li>Reset to base = delete field from profile delta (per-field button above; whole profile delete = <code>DELETE /api/profiles/{`{name}`}</code>).</li>
          <li>Delete blocked while active — server returns 409; switch to Default first.</li>
          <li>Env <code>OCODE_PROFILE</code> wins over window state for <code>alias ocode2='OCODE_PROFILE=work ocode'</code>.</li>
        </ul>
      </div>

      <ConfirmDialog
        open={pendingDelete !== null}
        title={`Delete profile "${pendingDelete?.name ?? ""}"?`}
        description={
          pendingDelete && (
            <>
              Removes {pendingDelete.overrideCount} override{pendingDelete.overrideCount === 1 ? "" : "s"} and{" "}
              {pendingDelete.credentialCount} key{pendingDelete.credentialCount === 1 ? "" : "s"} from{" "}
              <code>auth.profiles.json</code> — this cannot be undone.
            </>
          )
        }
        confirmLabel="Delete profile"
        pendingLabel="Deleting…"
        onConfirm={async () => {
          if (!pendingDelete) return
          await remove(pendingDelete)
          setPendingDelete(null)
        }}
        onCancel={() => setPendingDelete(null)}
      />

      <ConfirmDialog
        open={pendingKeyDelete !== null}
        title={`Remove ${pendingKeyDelete?.provider ?? ""} key from "${pendingKeyDelete?.name ?? ""}"?`}
        description={
          pendingKeyDelete && (
            <>
              The stored key is deleted from <code>auth.profiles.json</code> — this cannot be undone.
              That provider then falls back to the base <code>auth.json</code> or the environment.
            </>
          )
        }
        confirmLabel="Remove key"
        pendingLabel="Removing…"
        onConfirm={async () => {
          if (!pendingKeyDelete) return
          await deleteKey(pendingKeyDelete.name, pendingKeyDelete.provider)
          setPendingKeyDelete(null)
        }}
        onCancel={() => setPendingKeyDelete(null)}
      />

      {/* Replaces the native prompt(), which silently returns null in the
          Wails/WKWebView desktop webview, so renaming a profile was impossible
          in the desktop app. "default" variant: this confirms, it does not
          destroy. */}
      <ConfirmDialog
        open={pendingRename !== null}
        title="Rename profile?"
        description={
          pendingRename && (
            <>
              <div className="text-xs">
                The profile is renamed on disk. Its overrides and keys move with it.
              </div>
              <label className="mt-2 block text-xs font-medium" htmlFor="rename-profile-input">
                New name
              </label>
              <Input
                id="rename-profile-input"
                aria-label="New profile name"
                className="mt-1 h-8 text-sm"
                value={pendingRename.value}
                autoFocus
                onChange={(e) =>
                  setPendingRename({ ...pendingRename, value: e.target.value })
                }
                onKeyDown={(e) => {
                  // Enter submits; the dialog's default focus stays on Cancel
                  // so an accidental Enter cannot destroy anything.
                  if (e.key === "Enter") {
                    e.preventDefault()
                    void confirmRename()
                  }
                }}
              />
              <div className="mt-1 text-xs">Lowercase letters, digits, <code>_</code> and <code>-</code>, up to 32 characters.</div>
            </>
          )
        }
        confirmLabel="Rename"
        pendingLabel="Renaming…"
        confirmVariant="default"
        onConfirm={confirmRename}
        onCancel={() => setPendingRename(null)}
      />
    </div>
  )
}
