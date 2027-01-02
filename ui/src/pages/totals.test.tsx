import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import App from "../App";
import { Signed } from "../test/user";
import { api } from "../api";
import type { ExpensePage, Summary } from "../types";

const summary: Summary = {
  ytd: { income: 120000, expense: 45000.5, investment: 30000, savings: 74999.5 },
  month: { income: 10000, expense: 15000, investment: 2000, savings: -5000 },
  filtered: { income: 0, expense: 1300, investment: 0, savings: -1300 },
};
const page: ExpensePage = {
  items: [
    { id: 1, date: "2026-12-01", paymentMethod: null, paidBy: null, amount: 50000, category: { id: 3, name: "Salary", color: "#16a34a", type: "INCOME" }, subcategory: { id: 30, name: "Monthly Salary" }, description: "", recurringExpenseId: null },
    { id: 2, date: "2026-12-02", paymentMethod: null, paidBy: null, amount: 5000, category: { id: 4, name: "Stocks", color: "#2563eb", type: "INVESTMENT" }, subcategory: { id: 40, name: "Equity" }, description: "", recurringExpenseId: null },
    { id: 3, date: "2026-12-03", paymentMethod: null, paidBy: null, amount: 120, category: { id: 1, name: "Food", color: "#f97316", type: "EXPENSE" }, subcategory: { id: 10, name: "Dining" }, description: "", recurringExpenseId: null },
  ],
  page: 1, pageSize: 20, totalItems: 3, totalPages: 1, totalAmount: 55120,
};

beforeEach(() => {
  vi.spyOn(api, "categories").mockResolvedValue([]);
  vi.spyOn(api, "paymentMethods").mockResolvedValue([]);
  vi.spyOn(api, "participants").mockResolvedValue([]);
  vi.spyOn(api, "listExpenses").mockResolvedValue(page);
  vi.spyOn(api, "summary").mockResolvedValue(summary);
  vi.spyOn(api, "analytics").mockResolvedValue({ breakdownType: "EXPENSE", byCategory: [], byPaymentMethod: [], byPaidBy: [], monthly: [] });
  vi.spyOn(api, "spendSeries").mockResolvedValue({ breakdownType: "EXPENSE", granularity: "day", periods: [], truncated: false, categories: [] });
});
afterEach(() => vi.restoreAllMocks());

const renderList = (path = "/analytics") => render(<MemoryRouter initialEntries={[path]}><Signed><App /></Signed></MemoryRouter>);
const num = (s: string) => s.replace(/\s/g, "");

describe("savings totals", () => {
  it("shows year-to-date, this month and current-filter panels", async () => {
    renderList();
    const ytd = await screen.findByTestId("panel-ytd");
    await waitFor(() => expect(num(within(ytd).getByText(/74,999/).textContent!)).toBe("₹74,999.50"));
    expect(within(ytd).getByText("Year to date")).toBeInTheDocument();
    expect(num(within(ytd).getByText(/1,20,000/).textContent!)).toBe("₹1,20,000.00"); // income
    expect(num(within(ytd).getByText(/45,000/).textContent!)).toBe("₹45,000.50");      // expenses
    expect(within(ytd).getByText(/of which invested/).textContent).toMatch(/30,000/);
    expect(screen.getByTestId("panel-month")).toBeInTheDocument();
    expect(screen.getByTestId("panel-filtered")).toHaveTextContent("This month so far");
  });

  it("shows negative savings distinctly", async () => {
    renderList();
    const month = await screen.findByTestId("panel-month");
    await waitFor(() => expect(within(month).getByText(/5,000/, { selector: "strong" })).toHaveClass("neg"));
    expect(within(month).getByText(/5,000/, { selector: "strong" }).textContent).toContain("-");
  });

  it("requests the summary with the browser's date and the active filters", async () => {
    renderList("/analytics?categoryId=3&dateFrom=2026-12-01&page=2");
    await waitFor(() => expect(api.summary).toHaveBeenCalled());
    const [filters, today] = (api.summary as ReturnType<typeof vi.fn>).mock.calls[0];
    expect(filters).toMatchObject({ categoryId: "3", dateFrom: "2026-12-01" });
    expect(today).toMatch(/^\d{4}-\d{2}-\d{2}$/);
    expect(screen.getByTestId("panel-filtered")).toHaveTextContent("Filtered");
  });

  it("refreshes the summary when a filter changes", async () => {
    vi.spyOn(api, "categories").mockResolvedValue([{ id: 3, name: "Salary", color: "#16a34a", type: "INCOME", subcategories: [] }]);
    renderList();
    await screen.findByTestId("panel-ytd");
    await userEvent.selectOptions(screen.getByLabelText("Category"), "3");
    await waitFor(() => expect(api.summary).toHaveBeenLastCalledWith(expect.objectContaining({ categoryId: "3" }), expect.any(String)));
  });
});

describe("amounts by category type", () => {
  it("marks income with + and tags income/investment rows", async () => {
    renderList("/");
    const salary = (await screen.findByText("Salary")).closest("tr")!;
    expect(within(salary).getByText(/^\+/)).toBeInTheDocument();
    expect(within(salary).getByText("Income")).toBeInTheDocument();
    const stocks = screen.getByText("Stocks").closest("tr")!;
    expect(within(stocks).getByText("Investment")).toBeInTheDocument();
    expect(within(stocks).queryByText(/^\+/)).not.toBeInTheDocument();
    const food = screen.getByText("Food").closest("tr")!;
    expect(within(food).queryByText("Expense")).not.toBeInTheDocument();
    expect(within(food).queryByText(/^\+/)).not.toBeInTheDocument();
  });
});
