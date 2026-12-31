import { useCallback, useEffect, useState } from "react";
import { api, ApiError } from "../api";
import { useToast } from "../components/Toast";
import type { Participant } from "../types";

function errText(e: unknown, what: string): string {
  if (e instanceof ApiError) {
    const first = Object.values(e.fields)[0];
    return `${what}: ${first ?? e.message}`;
  }
  return `${what}: ${(e as Error).message}`;
}

export default function ParticipantsPage() {
  const toast = useToast();
  const [people, setPeople] = useState<Participant[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [name, setName] = useState("");

  const load = useCallback(async () => {
    try { setPeople(await api.participants()); setError(""); }
    catch (e) { setError((e as Error).message); }
    finally { setLoading(false); }
  }, []);
  useEffect(() => { void load(); }, [load]);

  async function run(fn: () => Promise<unknown>, ok: string, what: string): Promise<boolean> {
    try { await fn(); toast("success", ok); await load(); return true; }
    catch (e) { toast("error", errText(e, what)); return false; }
  }

  async function add(ev: React.FormEvent) {
    ev.preventDefault();
    if (!name.trim()) return toast("error", "Participant name is required");
    if (await run(() => api.createParticipant(name.trim()), "Participant added", "Could not add participant")) setName("");
  }

  return (
    <>
      <div className="page-head"><h1>Participants</h1></div>
      <form className="card cat-add" onSubmit={add}>
        <label>New participant
          <input type="text" placeholder="e.g. Sam" value={name} maxLength={100} onChange={(e) => setName(e.target.value)} />
        </label>
        <button className="btn primary">Add participant</button>
      </form>

      {error && <div className="alert">⚠ {error}</div>}
      {loading && <p className="empty">Loading…</p>}
      {!loading && people.length === 0 && !error && <p className="empty">No participants yet.</p>}
      {people.length > 0 && (
        <section className="card" aria-label="Participants">
          <ul className="simple-list">
            {people.map((p) => <PersonRow key={p.id} person={p} run={run} />)}
          </ul>
        </section>
      )}
    </>
  );
}

function PersonRow({ person, run }: { person: Participant; run: (fn: () => Promise<unknown>, ok: string, what: string) => Promise<boolean> }) {
  const [editing, setEditing] = useState(false);
  const [value, setValue] = useState(person.name);

  async function save() {
    if (await run(() => api.updateParticipant(person.id, value.trim()), "Participant updated", "Could not update participant")) setEditing(false);
  }
  async function remove() {
    if (!window.confirm(`Delete participant "${person.name}"?`)) return;
    await run(() => api.deleteParticipant(person.id), "Participant deleted", "Could not delete participant");
  }

  return (
    <li className="sub-row">
      {editing ? (
        <span className="edit-row">
          <input type="text" value={value} maxLength={100} aria-label="Participant name" onChange={(e) => setValue(e.target.value)} />
          <button className="btn primary sm" onClick={save}>Save</button>
          <button className="btn ghost sm" onClick={() => { setEditing(false); setValue(person.name); }}>Cancel</button>
        </span>
      ) : (
        <>
          <span className="name">👤 {person.name}</span>
          <button className="link-btn" onClick={() => setEditing(true)} aria-label={`Edit participant ${person.name}`}>Edit</button>
          <button className="link-btn del" onClick={remove} aria-label={`Delete participant ${person.name}`}>Delete</button>
        </>
      )}
    </li>
  );
}
