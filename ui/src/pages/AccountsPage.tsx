import { useCallback, useEffect, useState } from "react";
import { useNavigate } from "react-router-dom";
import { api, ApiError } from "../api";
import { useToast } from "../components/Toast";
import { useSession } from "../session";
import type { Account } from "../types";

function errText(e: unknown, what: string): string {
  if (e instanceof ApiError) return `${what}: ${Object.values(e.fields)[0] ?? e.message}`;
  return `${what}: ${(e as Error).message}`;
}

/** Administrators create, rename and delete accounts here, and choose which one to work in. */
export default function AccountsPage() {
  const { me, refresh } = useSession();
  const toast = useToast();
  const navigate = useNavigate();
  const [accounts, setAccounts] = useState<Account[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [name, setName] = useState("");

  const load = useCallback(async () => {
    try { setAccounts(await api.accounts()); setError(""); }
    catch (e) { setError((e as Error).message); }
    finally { setLoading(false); }
  }, []);
  useEffect(() => { if (me.isAdmin) void load(); }, [load, me.isAdmin]);

  if (!me.isAdmin) {
    return <p className="empty" role="alert">Only an administrator can manage accounts.</p>;
  }

  async function run(fn: () => Promise<unknown>, ok: string, what: string): Promise<boolean> {
    try { await fn(); toast("success", ok); await load(); await refresh(); return true; }
    catch (e) { toast("error", errText(e, what)); return false; }
  }

  async function add(ev: React.FormEvent) {
    ev.preventDefault();
    if (!name.trim()) return toast("error", "Account name is required");
    if (await run(() => api.createAccount(name.trim()), "Account created", "Could not create account")) setName("");
  }

  async function open(a: Account) {
    try {
      await api.selectAccount(a.id);
      await refresh();
      navigate("/");
    } catch (e) { toast("error", errText(e, "Could not open account")); }
  }

  return (
    <>
      <div className="page-head"><h1>Accounts</h1></div>
      {!me.account && <div className="notice" role="status">Choose an account to start working in it.</div>}
      <form className="card cat-add" onSubmit={add}>
        <label>New account
          <input type="text" placeholder="e.g. Sharma family" value={name} maxLength={100} onChange={(e) => setName(e.target.value)} />
        </label>
        <button className="btn primary">Create account</button>
      </form>

      {error && <div className="alert">⚠ {error}</div>}
      {loading && <p className="empty">Loading…</p>}
      {!loading && accounts.length === 0 && !error && <p className="empty">No accounts yet. Create the first one above.</p>}
      {accounts.length > 0 && (
        <section className="card" aria-label="Accounts">
          <ul className="simple-list">
            {accounts.map((a) => (
              <AccountRow key={a.id} account={a} current={me.account?.id === a.id} run={run} open={open} />
            ))}
          </ul>
        </section>
      )}
    </>
  );
}

type Run = (fn: () => Promise<unknown>, ok: string, what: string) => Promise<boolean>;

function AccountRow({ account, current, run, open }: { account: Account; current: boolean; run: Run; open: (a: Account) => void }) {
  const [mode, setMode] = useState<"view" | "rename" | "delete">("view");
  const [value, setValue] = useState(account.name);
  const [confirm, setConfirm] = useState("");

  async function save() {
    if (await run(() => api.updateAccount(account.id, value.trim()), "Account renamed", "Could not rename account")) setMode("view");
  }
  async function remove() {
    if (await run(() => api.deleteAccount(account.id, confirm), "Account deleted", "Could not delete account")) setMode("view");
  }

  return (
    <li className="sub-row account-row">
      {mode === "rename" ? (
        <span className="edit-row">
          <input type="text" value={value} maxLength={100} aria-label="Account name" onChange={(e) => setValue(e.target.value)} />
          <button className="btn primary sm" onClick={save}>Save</button>
          <button className="btn ghost sm" onClick={() => { setMode("view"); setValue(account.name); }}>Cancel</button>
        </span>
      ) : (
        <>
          <span className="account-name">
            <span className="account-title">
              {account.name}
              {current && <span className="chip current">Current</span>}
            </span>
            <span className="muted small">{account.participantCount} {account.participantCount === 1 ? "participant" : "participants"}</span>
          </span>
          <span className="row-actions">
            {!current && <button className="btn primary sm" onClick={() => open(account)}>Open</button>}
            <button className="btn ghost sm" onClick={() => setMode("rename")}>Rename</button>
            <button className="btn ghost sm danger" onClick={() => setMode("delete")}>Delete</button>
          </span>
        </>
      )}
      {mode === "delete" && (
        <div className="danger-zone" role="group" aria-label={`Delete ${account.name}`}>
          <p>
            This permanently deletes <strong>{account.name}</strong> with all of its expenses, categories, payment methods and
            participants, and signs its participants out. It cannot be undone.
          </p>
          <label>Type the account name to confirm
            <input type="text" value={confirm} autoComplete="off" onChange={(e) => setConfirm(e.target.value)} />
          </label>
          <span className="edit-row">
            <button className="btn danger sm" disabled={confirm.trim() !== account.name} onClick={remove}>Delete account and all its data</button>
            <button className="btn ghost sm" onClick={() => { setMode("view"); setConfirm(""); }}>Cancel</button>
          </span>
        </div>
      )}
    </li>
  );
}
