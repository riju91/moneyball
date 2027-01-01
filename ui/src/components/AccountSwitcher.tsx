import { useEffect, useState } from "react";
import { api } from "../api";
import { useSession } from "../session";
import type { Account } from "../types";

/**
 * The account the user is working in. Participants belong to exactly one, so they just see its
 * name; administrators can switch between all of them.
 */
export default function AccountSwitcher() {
  const { me, refresh } = useSession();
  const [accounts, setAccounts] = useState<Account[]>([]);

  useEffect(() => {
    if (!me.isAdmin) return;
    let live = true;
    api.accounts().then((a) => live && setAccounts(a)).catch(() => undefined);
    return () => { live = false; };
  }, [me]);

  if (!me.isAdmin) {
    return me.account ? <span className="account-chip" title="Your account">🏠 {me.account.name}</span> : null;
  }
  async function choose(value: string) {
    if (!value) return;
    await api.selectAccount(Number(value));
    await refresh();
  }
  return (
    <label className="account-switch">
      <span className="sr-only">Account</span>
      <select aria-label="Account" value={me.account?.id ?? ""} onChange={(e) => void choose(e.target.value)}>
        {!me.account && <option value="">Choose account…</option>}
        {accounts.map((a) => <option key={a.id} value={a.id}>{a.name}</option>)}
      </select>
    </label>
  );
}
