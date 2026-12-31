import { useEffect, useState, type FormEvent, type ReactNode } from "react";
import { api, ApiError } from "../api";
import { basicHeader, isSignedIn, onAuthChange, setCredentials } from "../auth";

/** Renders its children only while signed in. Credentials live in memory only (see auth.ts). */
export default function LoginGate({ children }: { children: ReactNode }) {
  const [signedIn, setSignedIn] = useState(isSignedIn());
  useEffect(() => onAuthChange(() => setSignedIn(isSignedIn())), []);
  return signedIn ? <>{children}</> : <LoginScreen />;
}

function LoginScreen() {
  const [user, setUser] = useState("");
  const [pass, setPass] = useState("");
  const [busy, setBusy] = useState(false);
  const [slow, setSlow] = useState(false);
  const [error, setError] = useState("");

  // free hosting wakes up slowly: tell the user instead of looking frozen
  useEffect(() => {
    if (!busy) { setSlow(false); return; }
    const t = setTimeout(() => setSlow(true), 4000);
    return () => clearTimeout(t);
  }, [busy]);

  async function submit(e: FormEvent) {
    e.preventDefault();
    if (!user.trim() || !pass) return setError("Enter your username and password");
    setBusy(true); setError("");
    // verify against the server first; setCredentials only on success
    try {
      await api.checkCredentials(basicHeader(user.trim(), pass));
      setCredentials(user.trim(), pass);
    } catch (err) {
      setError(err instanceof ApiError && err.status === 401 ? "Wrong username or password" : (err as Error).message);
    } finally { setBusy(false); }
  }

  return (
    <main className="login">
      <form className="card login-card" onSubmit={submit} aria-label="Sign in">
        <div className="login-logo" aria-hidden="true">💰</div>
        <h1>Moneyball</h1>
        <p className="muted">Sign in to your expense tracker</p>
        <label className="field"><span>Username</span>
          <input autoComplete="username" autoCapitalize="none" autoCorrect="off" value={user} onChange={(e) => setUser(e.target.value)} />
        </label>
        <label className="field"><span>Password</span>
          <input type="password" autoComplete="current-password" value={pass} onChange={(e) => setPass(e.target.value)} />
        </label>
        {error && <div className="alert" role="alert">{error}</div>}
        {busy && slow && <p className="muted" role="status">Waking up the server… this can take up to a minute.</p>}
        <button className="btn primary" type="submit" disabled={busy}>{busy ? "Signing in…" : "Sign in"}</button>
      </form>
    </main>
  );
}
