import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from "react";
import { api, ApiError, setSessionHandlers } from "./api";
import LoginPage from "./components/LoginPage";
import type { Me } from "./types";

export interface SessionValue {
  me: Me;
  /** reload who is signed in (after choosing or changing an account) */
  refresh: () => Promise<void>;
  signOut: () => Promise<void>;
}

const Ctx = createContext<SessionValue | null>(null);
/** The provider used by the gate, and by tests to supply a fixed user. */
export const SessionValueProvider = Ctx.Provider;

export function useSession(): SessionValue {
  const v = useContext(Ctx);
  if (!v) throw new Error("useSession must be used inside the session gate");
  return v;
}

type State =
  | { status: "loading" }
  | { status: "out" }
  | { status: "in"; me: Me }
  | { status: "offline"; message: string };

/**
 * Renders the app only for a signed-in user, and the sign-in page otherwise. The login itself is
 * an HttpOnly cookie the browser holds, so the page only ever asks the server who it is.
 */
export default function SessionGate({ children }: { children: ReactNode }) {
  const [state, setState] = useState<State>({ status: "loading" });

  const load = useCallback(async () => {
    try {
      setState({ status: "in", me: await api.me() });
    } catch (e) {
      if (e instanceof ApiError && e.status === 401) setState({ status: "out" });
      else setState({ status: "offline", message: (e as Error).message });
    }
  }, []);

  useEffect(() => {
    setSessionHandlers({
      unauthorized: () => setState({ status: "out" }),
      accountRequired: () => { void load(); },
    });
    void load();
    return () => setSessionHandlers({});
  }, [load]);

  const signOut = useCallback(async () => {
    try { await api.logout(); } catch { /* the cookie is cleared server-side; either way we show the sign-in page */ }
    setState({ status: "out" });
  }, []);

  const value = useMemo<SessionValue | null>(
    () => (state.status === "in" ? { me: state.me, refresh: load, signOut } : null),
    [state, load, signOut],
  );

  if (state.status === "loading") return <main className="login"><p className="muted" role="status">Loading…</p></main>;
  if (state.status === "out") return <LoginPage />;
  if (state.status === "offline") {
    return (
      <main className="login">
        <div className="card login-card" role="alert">
          <div className="login-logo" aria-hidden="true">📡</div>
          <h1>Can't reach Moneyball</h1>
          <p className="muted">{state.message}</p>
          <button className="btn primary" onClick={() => { setState({ status: "loading" }); void load(); }}>Try again</button>
        </div>
      </main>
    );
  }
  return <Ctx.Provider value={value!}>{children}</Ctx.Provider>;
}
