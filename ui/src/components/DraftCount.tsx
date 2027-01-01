import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from "react";
import { useLocation } from "react-router-dom";
import { api } from "../api";

interface DraftCountValue {
  /** drafts waiting for review, or null while unknown */
  count: number | null;
  /** ask the server again, after approving or discarding */
  refresh: () => void;
}

const Ctx = createContext<DraftCountValue>({ count: null, refresh: () => {} });
export const useDraftCount = () => useContext(Ctx);

/** Keeps the "Drafts" badge in the header current: it reloads on every page change and on demand. */
export function DraftCountProvider({ children }: { children: ReactNode }) {
  const [count, setCount] = useState<number | null>(null);
  const { pathname } = useLocation();
  const refresh = useCallback(() => {
    void api.pendingDraftCount().then((n) => { if (n !== null) setCount(n); });
  }, []);
  useEffect(refresh, [refresh, pathname]);
  const value = useMemo(() => ({ count, refresh }), [count, refresh]);
  return <Ctx.Provider value={value}>{children}</Ctx.Provider>;
}
