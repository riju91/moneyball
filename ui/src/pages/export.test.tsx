import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import App from "../App";
import { Signed } from "../test/user";
import { api, ApiError } from "../api";
import * as download from "../download";
import type { ExpensePage } from "../types";

const row = (id: number) => ({
  id, date: "2026-03-04", amount: 100, description: "", recurringExpenseId: null, paymentMethod: null, paidBy: null,
  category: { id: 1, name: "Food", color: "#f97316", type: "EXPENSE" }, subcategory: { id: 10, name: "Dining" },
});
const pageOf = (n: number): ExpensePage => ({ items: Array.from({ length: Math.min(n, 20) }, (_, i) => row(i + 1)) as never, page: 1, pageSize: 20, totalItems: n, totalPages: Math.ceil(n / 20), totalAmount: n * 100 });
const csv = new Blob(["\uFEFFID,Date\n1,2026-03-04\n"], { type: "text/csv" });

beforeEach(() => {
  vi.spyOn(api, "categories").mockResolvedValue([]);
  vi.spyOn(api, "paymentMethods").mockResolvedValue([]);
  vi.spyOn(api, "participants").mockResolvedValue([]);
  vi.spyOn(api, "listExpenses").mockResolvedValue(pageOf(45));
  vi.spyOn(api, "exportExpenses").mockResolvedValue(csv);
  vi.spyOn(download, "saveFile").mockResolvedValue();
});
afterEach(() => vi.restoreAllMocks());
const renderAt = (path: string) => render(<MemoryRouter initialEntries={[path]}><Signed><App /></Signed></MemoryRouter>);

describe("export CSV button", () => {
  it("exports every filtered entry (not just the page) with the current filters", async () => {
    renderAt("/?categoryType=INCOME&categoryId=3&dateFrom=2026-01-01&dateTo=2026-01-31&paidById=2&page=2");
    await userEvent.click(await screen.findByRole("button", { name: /Export CSV/ }));
    await waitFor(() => expect(api.exportExpenses).toHaveBeenCalledTimes(1));
    expect(api.exportExpenses).toHaveBeenCalledWith(expect.objectContaining({ categoryType: "INCOME", categoryId: "3", dateFrom: "2026-01-01", dateTo: "2026-01-31", paidById: "2" }));
    await waitFor(() => expect(download.saveFile).toHaveBeenCalledWith(csv, "moneyball-expenses-2026-01-01_to_2026-01-31.csv"));
    expect(await screen.findByText("Exported 45 entries to CSV")).toBeInTheDocument();
  });

  it("is only offered when there is something to export", async () => {
    vi.mocked(api.listExpenses).mockResolvedValue(pageOf(0));
    renderAt("/?all=1");
    await screen.findByText("No expenses yet.");
    expect(screen.queryByRole("button", { name: /Export CSV/ })).toBeNull();
  });

  it("says how many entries will be exported and uses the singular for one", async () => {
    vi.mocked(api.listExpenses).mockResolvedValue(pageOf(1));
    renderAt("/?all=1");
    expect(await screen.findByText("1 entry")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: /Export CSV/ }));
    expect(await screen.findByText("Exported 1 entry to CSV")).toBeInTheDocument();
  });

  it("disables the button while the export is running", async () => {
    let finish!: (b: Blob) => void;
    vi.mocked(api.exportExpenses).mockReturnValue(new Promise<Blob>((r) => (finish = r)));
    renderAt("/?all=1");
    await userEvent.click(await screen.findByRole("button", { name: /Export CSV/ }));
    const busy = await screen.findByRole("button", { name: "Exporting…" });
    expect(busy).toBeDisabled();
    finish(csv);
    await waitFor(() => expect(screen.getByRole("button", { name: /Export CSV/ })).toBeEnabled());
  });

  it("shows the server's error and lets you retry", async () => {
    vi.mocked(api.exportExpenses).mockRejectedValueOnce(new ApiError(500, "internal error"));
    renderAt("/?all=1");
    await userEvent.click(await screen.findByRole("button", { name: /Export CSV/ }));
    expect(await screen.findByText("internal error")).toBeInTheDocument();
    expect(download.saveFile).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole("button", { name: /Export CSV/ }));
    await waitFor(() => expect(download.saveFile).toHaveBeenCalled());
  });

  it("reports a failure to save the file too", async () => {
    vi.mocked(download.saveFile).mockRejectedValueOnce(new Error("disk full"));
    renderAt("/?all=1");
    await userEvent.click(await screen.findByRole("button", { name: /Export CSV/ }));
    expect(await screen.findByText("disk full")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /Export CSV/ })).toBeEnabled();
  });
});
