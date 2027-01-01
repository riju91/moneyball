import { useCallback, useEffect, useState } from "react";
import { api, ApiError } from "../api";
import { useToast } from "../components/Toast";
import { useSession } from "../session";
import type { ApiKey, NewApiKey, Participant } from "../types";

const when = (iso: string | null) => (iso ? new Date(iso).toLocaleString("en-IN", { dateStyle: "medium", timeStyle: "short" }) : "never");

/** Keys that let another app send draft expenses into this account. Administrators only. */
export default function ApiKeysPage() {
  const { me } = useSession();
  const toast = useToast();
  const [keys, setKeys] = useState<ApiKey[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [name, setName] = useState("");
  const [people, setPeople] = useState<Participant[]>([]);
  const [personId, setPersonId] = useState(""); // "" = nobody
  const [fresh, setFresh] = useState<NewApiKey | null>(null);

  const load = useCallback(async () => {
    try { setKeys(await api.apiKeys()); setError(""); }
    catch (e) { setError((e as Error).message); }
    finally { setLoading(false); }
  }, []);
  useEffect(() => { if (me.isAdmin) void load(); else setLoading(false); }, [load, me.isAdmin]);
  // the participants to choose from; without them the page still works, a key just has nobody to name
  useEffect(() => { if (me.isAdmin) api.participants().then(setPeople).catch(() => setPeople([])); }, [me.isAdmin]);

  if (!me.isAdmin) return <p className="muted">Only an administrator can manage API keys.</p>;

  async function create(ev: React.FormEvent) {
    ev.preventDefault();
    if (!name.trim()) return toast("error", "Give the key a name, for example the app that will use it");
    try {
      setFresh(await api.createApiKey(name.trim(), personId ? Number(personId) : null));
      setName("");
      setPersonId("");
      await load();
    } catch (e) {
      toast("error", e instanceof ApiError ? (Object.values(e.fields)[0] ?? e.message) : (e as Error).message);
    }
  }

  async function revoke(k: ApiKey) {
    if (!window.confirm(`Revoke "${k.name}"? Apps using it will stop working immediately, and the key is deleted for good. Drafts it already sent stay in the review list.`)) return;
    try {
      await api.revokeApiKey(k.id);
      if (fresh?.id === k.id) setFresh(null);
      toast("success", "Key revoked");
      await load();
    } catch (e) { toast("error", (e as Error).message); }
  }

  async function copy(text: string) {
    try { await navigator.clipboard.writeText(text); toast("success", "Copied"); }
    catch { toast("error", "Could not copy. Select the text and copy it yourself."); }
  }

  const endpoint = `${window.location.origin}/api/v1/integrations/drafts`;
  const curl = `curl -X POST ${endpoint} \\
  -H "Authorization: Bearer ${fresh?.secret ?? "<your key>"}" \\
  -H "Content-Type: application/json" \\
  -d '{"date":"2027-01-05","amount":450.50,"category":"Food","description":"Lunch","externalId":"txn-123"}'`;

  return (
    <>
      <div className="page-head"><h1>API keys</h1></div>
      <p className="muted draft-intro">
        Another app uses a key to send draft expenses into <strong>{me.account?.name ?? "this account"}</strong>. A key can only create and read its own drafts, nothing else.
      </p>

      <form className="card cat-add" onSubmit={create}>
        <label>New key
          <input type="text" placeholder="e.g. SMS reader" value={name} maxLength={100} onChange={(e) => setName(e.target.value)} />
        </label>
        <label>Paid by
          <select value={personId} onChange={(e) => setPersonId(e.target.value)}>
            <option value="">Nobody (decided at review)</option>
            {people.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
          </select>
        </label>
        <button className="btn primary">Create key</button>
      </form>
      <p className="muted small key-hint">
        Drafts sent with a key are marked as paid by the person you pick here, unless the app names someone itself.
      </p>

      {fresh && (
        <section className="card key-secret" role="alert" aria-label="New API key">
          <strong>Copy this key now. It will not be shown again.</strong>
          <div className="secret-row">
            <code data-testid="api-secret">{fresh.secret}</code>
            <button type="button" className="btn primary sm" onClick={() => copy(fresh.secret)}>Copy key</button>
          </div>
          <div className="secret-row">
            <pre>{curl}</pre>
            <button type="button" className="btn ghost sm" onClick={() => copy(curl)}>Copy example</button>
          </div>
          <button type="button" className="btn ghost sm" onClick={() => setFresh(null)}>I have saved it</button>
        </section>
      )}

      {error && <div className="alert">⚠ {error}</div>}
      {loading && <p className="empty">Loading…</p>}
      {!loading && keys.length === 0 && !error && <p className="empty">No keys yet.</p>}
      {keys.length > 0 && (
        <section className="card" aria-label="API keys">
          <ul className="simple-list">
            {keys.map((k) => (
              <li key={k.id} className="sub-row key-row">
                <span className="name">
                  🔑 {k.name} <code className="prefix">{k.prefix}…</code>
                  <span className="muted small person-email">
                    Created {when(k.createdAt)}{k.createdBy ? ` by ${k.createdBy}` : ""} · last used {when(k.lastUsedAt)}
                  </span>
                  <span className="muted small person-email">
                    {k.participantName ? `Drafts are paid by ${k.participantName}` : "No payer: chosen at review"}
                  </span>
                </span>
                <button className="link-btn del" onClick={() => revoke(k)} aria-label={`Revoke key ${k.name}`}>Revoke</button>
              </li>
            ))}
          </ul>
        </section>
      )}
    </>
  );
}
