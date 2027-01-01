import { afterEach, describe, expect, it, vi } from "vitest";
import { api, ApiError, setSessionHandlers } from "./api";

const json = (status: number, body: unknown) =>
  new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });

afterEach(() => { vi.unstubAllGlobals(); setSessionHandlers({}); });

describe("api client and the session", () => {
  it("sends the session cookie and the CSRF header on every call, and no Authorization header", async () => {
    const f = vi.fn().mockResolvedValue(json(200, []));
    vi.stubGlobal("fetch", f);
    await api.categories();
    await api.createAccount("X").catch(() => undefined);
    for (const [, init] of f.mock.calls) {
      expect(init.credentials).toBe("same-origin");
      expect(init.headers["X-Requested-With"]).toBe("moneyball");
      expect(init.headers.Authorization).toBeUndefined();
    }
  });

  it("calls the unauthorized handler on a 401", async () => {
    const unauthorized = vi.fn();
    setSessionHandlers({ unauthorized });
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(json(401, { error: { code: "UNAUTHENTICATED", message: "Sign in required" } })));
    await expect(api.categories()).rejects.toMatchObject({ status: 401 });
    expect(unauthorized).toHaveBeenCalledTimes(1);
  });

  it("does not treat the 401 of the who-am-i check as a lost session", async () => {
    const unauthorized = vi.fn();
    setSessionHandlers({ unauthorized });
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(json(401, { error: { message: "Sign in required" } })));
    await expect(api.me()).rejects.toMatchObject({ status: 401 });
    expect(unauthorized).not.toHaveBeenCalled();
  });

  it("calls the account handler when an administrator has not chosen an account", async () => {
    const accountRequired = vi.fn();
    setSessionHandlers({ accountRequired });
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(json(409, { error: { code: "ACCOUNT_REQUIRED", message: "Choose an account" } })));
    const err = await api.categories().catch((e) => e as ApiError);
    expect(err).toMatchObject({ status: 409, code: "ACCOUNT_REQUIRED" });
    expect(accountRequired).toHaveBeenCalledTimes(1);
  });

  it("keeps other errors quiet for the handlers", async () => {
    const h = { unauthorized: vi.fn(), accountRequired: vi.fn() };
    setSessionHandlers(h);
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(json(409, { error: { code: "CONFLICT", message: "in use" } })));
    await expect(api.deleteCategory(1)).rejects.toMatchObject({ status: 409, code: "CONFLICT" });
    expect(h.unauthorized).not.toHaveBeenCalled();
    expect(h.accountRequired).not.toHaveBeenCalled();
  });

  it("builds the admin requests", async () => {
    const f = vi.fn().mockResolvedValue(new Response(null, { status: 204 }));
    vi.stubGlobal("fetch", f);
    await api.selectAccount(7);
    await api.deleteAccount(3, "Sharma & Sons");
    await api.logout();
    expect(f.mock.calls[0][0]).toBe("/api/v1/auth/account");
    expect(JSON.parse(f.mock.calls[0][1].body)).toEqual({ accountId: 7 });
    expect(f.mock.calls[1][0]).toBe("/api/v1/accounts/3?confirmName=Sharma%20%26%20Sons");
    expect(f.mock.calls[1][1].method).toBe("DELETE");
    expect(f.mock.calls[2][0]).toBe("/api/v1/auth/logout");
  });
});
