import { afterEach, describe, expect, it, vi } from "vitest";
import { api, ApiError } from "./api";
import { saveFile } from "./download";
import { exportFilename } from "./format";

afterEach(() => { vi.restoreAllMocks(); vi.unstubAllGlobals(); });

describe("api.exportExpenses", () => {
  it("requests the export endpoint with the filters but without the page, as the signed-in session", async () => {
    const f = vi.fn().mockResolvedValue(new Response("\uFEFFID\n", { status: 200, headers: { "Content-Type": "text/csv" } }));
    vi.stubGlobal("fetch", f);
    const blob = await api.exportExpenses({ categoryType: "INCOME", dateFrom: "2026-01-01", paidById: "", page: "3" });
    const [url, init] = f.mock.calls[0];
    expect(url).toBe("/api/v1/expenses/export?categoryType=INCOME&dateFrom=2026-01-01");
    expect(init.headers.Authorization).toBeUndefined();
    expect(init.credentials).toBe("same-origin");
    expect(init.headers["X-Requested-With"]).toBe("moneyball");
    expect(init.headers.Accept).toBe("text/csv");
    expect(blob).toBeInstanceOf(Blob);
    expect(blob.size).toBeGreaterThan(0);
  });

  it("turns error responses into ApiError, like every other call", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response(JSON.stringify({ error: { message: "bad date" } }), { status: 400, headers: { "Content-Type": "application/json" } })));
    await expect(api.exportExpenses({ dateFrom: "x" })).rejects.toMatchObject({ status: 400, message: "bad date" });
    vi.stubGlobal("fetch", vi.fn().mockRejectedValue(new TypeError("Failed to fetch")));
    await expect(api.exportExpenses({})).rejects.toMatchObject({ status: 0 });
    await expect(api.exportExpenses({})).rejects.toBeInstanceOf(ApiError);
  });
});

describe("exportFilename", () => {
  it("names the file after the date range, else today", () => {
    expect(exportFilename({ dateFrom: "2026-12-01", dateTo: "2026-12-31" }, "2027-01-05")).toBe("moneyball-expenses-2026-12-01_to_2026-12-31.csv");
    expect(exportFilename({ dateFrom: "2026-12-01" }, "2027-01-05")).toBe("moneyball-expenses-from_2026-12-01.csv");
    expect(exportFilename({ dateTo: "2026-12-31" }, "2027-01-05")).toBe("moneyball-expenses-until_2026-12-31.csv");
    expect(exportFilename({}, "2027-01-05")).toBe("moneyball-expenses-2027-01-05.csv");
  });
});

describe("saveFile in a browser", () => {
  it("downloads through a temporary link and cleans it up", async () => {
    const create = vi.fn().mockReturnValue("blob:fake");
    const revoke = vi.fn();
    vi.stubGlobal("URL", Object.assign(URL, { createObjectURL: create, revokeObjectURL: revoke }));
    vi.useFakeTimers();
    let clicked: HTMLAnchorElement | undefined;
    vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function (this: HTMLAnchorElement) { clicked = this; });
    const blob = new Blob(["a,b"], { type: "text/csv" });
    await saveFile(blob, "moneyball-expenses-x.csv");
    expect(create).toHaveBeenCalledWith(blob);
    expect(clicked?.download).toBe("moneyball-expenses-x.csv");
    expect(clicked?.href).toBe("blob:fake");
    expect(document.querySelector("a[download]")).toBeNull(); // removed again
    expect(revoke).not.toHaveBeenCalled();
    vi.advanceTimersByTime(10_000);
    expect(revoke).toHaveBeenCalledWith("blob:fake");
    vi.useRealTimers();
  });
});
