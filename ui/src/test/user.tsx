import { vi } from "vitest";
import type { ReactNode } from "react";
import { SessionValueProvider } from "../session";
import type { Me } from "../types";

export const participantMe: Me = {
  email: "riju@example.com", name: "Riju", isAdmin: false,
  participant: { id: 1, name: "Riju" }, account: { id: 1, name: "Alpha" },
};
export const adminMe: Me = {
  email: "admin@example.com", name: "Admin", isAdmin: true, participant: null, account: { id: 1, name: "Alpha" },
};

export const session = { refresh: vi.fn().mockResolvedValue(undefined), signOut: vi.fn().mockResolvedValue(undefined) };

/** Renders its children as a signed-in user. Pages are tested as an administrator by default, since it can do everything. */
export function Signed({ me = adminMe, children }: { me?: Me; children: ReactNode }) {
  return <SessionValueProvider value={{ me, ...session }}>{children}</SessionValueProvider>;
}
