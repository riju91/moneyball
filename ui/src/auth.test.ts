import { afterEach, describe, expect, it, vi } from "vitest";
import { api, ApiError } from "./api";
import { authHeader, basicHeader, clearCredentials, isSignedIn, onAuthChange, setCredentials } from "./auth";

afterEach(() => { clearCredentials(); vi.restoreAllMocks(); vi.unstubAllGlobals(); });

describe("in-memory credentials", () => {
  it("encodes basic auth, including non-ASCII passwords", () => {
    expect(basicHeader("riju", "pw")).toBe("Basic " + btoa("riju:pw"));
    const h = basicHeader("riju", "pä₹ss");
    const decoded = new TextDecoder().decode(Uint8Array.from(atob(h.slice(6)), (c) => c.charCodeAt(0)));
    expect(decoded).toBe("riju:pä₹ss");
  });

  it("starts signed out, signs in and out, and notifies listeners", () => {
    const seen: boolean[] = [];
    const off = onAuthChange(() => seen.push(isSignedIn()));
    expect(isSignedIn()).toBe(false);
    setCredentials("a", "b");
    expect(isSignedIn()).toBe(true);
    expect(authHeader()).toBe(basicHeader("a", "b"));
    clearCredentials();
    expect(authHeader()).toBeNull();
    off();
    setCredentials("a", "b");
    expect(seen).toEqual([true, false]); // unsubscribed listener hears nothing more
  });

  it("never touches browser storage", () => {
    const set = vi.spyOn(Storage.prototype, "setItem");
    setCredentials("a", "secret");
    expect(set).not.toHaveBeenCalled();
    expect(document.cookie).toBe("");
    expect(JSON.stringify({ ...localStorage, ...sessionStorage })).not.toContain("secret");
  });
});

describe("api client", () => {
  const ok = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });

  it("sends the Authorization header once signed in, and none before", async () => {
    const f = vi.fn().mockResolvedValue(ok([]));
    vi.stubGlobal("fetch", f);
    await api.categories();
    expect((f.mock.calls[0][1].headers as Record<string, string>).Authorization).toBeUndefined();
    setCredentials("riju", "pw");
    await api.categories();
    expect((f.mock.calls[1][1].headers as Record<string, string>).Authorization).toBe(basicHeader("riju", "pw"));
  });

  it("checkCredentials uses the given header, not the stored one", async () => {
    const f = vi.fn().mockResolvedValue(ok([]));
    vi.stubGlobal("fetch", f);
    setCredentials("stored", "x");
    await api.checkCredentials(basicHeader("candidate", "y"));
    expect((f.mock.calls[0][1].headers as Record<string, string>).Authorization).toBe(basicHeader("candidate", "y"));
    expect(authHeader()).toBe(basicHeader("stored", "x")); // unchanged
  });

  it("maps network failures to a friendly status-0 error", async () => {
    vi.stubGlobal("fetch", vi.fn().mockRejectedValue(new TypeError("Failed to fetch")));
    await expect(api.categories()).rejects.toMatchObject({ status: 0, message: expect.stringContaining("Cannot reach") });
  });

  it("maps a timeout to a friendly message", async () => {
    const abort = Object.assign(new Error("aborted"), { name: "AbortError" });
    vi.stubGlobal("fetch", vi.fn().mockRejectedValue(abort));
    await expect(api.categories()).rejects.toMatchObject({ status: 0, message: expect.stringContaining("too long") });
  });

  it("keeps surfacing server errors as ApiError", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(ok({ error: { message: "nope" } }, 400)));
    await expect(api.categories()).rejects.toBeInstanceOf(ApiError);
  });
});
