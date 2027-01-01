import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import App from "../App";
import { Signed } from "../test/user";
import { api } from "../api";
import type { ExpensePage } from "../types";

const row = (id: number, over: Record<string, unknown> = {}) => ({
  id, date: "2026-12-01", amount: 100, description: "", recurringExpenseId: null, paymentMethod: null, paidBy: null,
  category: { id: 1, name: "Food", color: "#f97316", type: "EXPENSE" }, subcategory: { id: 10, name: "Dining" }, ...over,
});
const page: ExpensePage = {
  items: [
    row(1, { paidBy: { id: 1, name: "Riju" }, description: "lunch" }),
    row(2), // no payer, no description, no payment method
  ] as never,
  page: 1, pageSize: 20, totalItems: 2, totalPages: 1, totalAmount: 200,
};

beforeEach(() => {
  vi.spyOn(api, "categories").mockResolvedValue([]);
  vi.spyOn(api, "paymentMethods").mockResolvedValue([]);
  vi.spyOn(api, "participants").mockResolvedValue([]);
  vi.spyOn(api, "listExpenses").mockResolvedValue(page);
  vi.spyOn(api, "summary").mockResolvedValue({ ytd: z(), month: z(), filtered: z() });
});
afterEach(() => vi.restoreAllMocks());
function z() { return { income: 0, expense: 0, investment: 0, savings: 0 }; }
const renderAt = (path: string) => render(<MemoryRouter initialEntries={[path]}><Signed><App /></Signed></MemoryRouter>);

describe("mobile layout hooks", () => {
  it("collapses the filters behind a toggle that reports its state", async () => {
    renderAt("/?all=1");
    const toggle = await screen.findByRole("button", { name: /^Filters/ });
    expect(toggle).toHaveAttribute("aria-expanded", "false");
    const body = document.getElementById("filters-body")!;
    expect(body).not.toHaveClass("open");
    await userEvent.click(toggle);
    expect(toggle).toHaveAttribute("aria-expanded", "true");
    expect(body).toHaveClass("open");
    await userEvent.click(toggle);
    expect(body).not.toHaveClass("open");
  });

  it("shows how many filters are active on the toggle", async () => {
    renderAt("/?categoryType=INCOME&dateFrom=2026-12-01&dateTo=2026-12-31&paidById=1");
    // type + date range (counted once) + payer
    expect(await screen.findByLabelText("3 active")).toHaveTextContent("3");
  });

  it("shows no badge when nothing is filtered", async () => {
    renderAt("/?all=1");
    await screen.findByRole("button", { name: /^Filters/ });
    expect(screen.queryByLabelText(/active$/)).toBeNull();
  });

  it("tags row cells so phones can lay entries out as cards", async () => {
    renderAt("/?all=1");
    await waitFor(() => expect(document.querySelectorAll("tr.clickable")).toHaveLength(2));
    const [full, bare] = Array.from(document.querySelectorAll("tr.clickable"));
    for (const c of ["c-date", "c-cat", "c-sub", "c-pay", "c-by", "c-desc", "c-amt"]) {
      expect(full.querySelector("." + c), c).not.toBeNull();
    }
    // empty optional cells are flagged so the phone layout can hide them
    expect(full.querySelector(".c-by")).not.toHaveClass("is-empty");
    expect(full.querySelector(".c-desc")).not.toHaveClass("is-empty");
    for (const c of ["c-by", "c-desc", "c-pay"]) expect(bare.querySelector("." + c), c).toHaveClass("is-empty");
  });

  it("hides the floating add button on form pages but keeps it on lists", async () => {
    const { unmount } = renderAt("/?all=1");
    await screen.findByRole("button", { name: /^Filters/ });
    expect(document.querySelector("header.app-header")).not.toHaveClass("no-fab");
    unmount();
    renderAt("/expenses/new");
    expect(document.querySelector("header.app-header")).toHaveClass("no-fab");
  });

});
