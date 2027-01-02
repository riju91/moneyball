import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, useLocation } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import App from "../App";
import { Signed } from "../test/user";
import { api } from "../api";
import { monthStartISO, todayISO } from "../format";
import type { Analytics } from "../types";

const zero = { income: 0, expense: 0, investment: 0, savings: 0 };
const data: Analytics = {
  breakdownType: "EXPENSE",
  byCategory: [
    { id: 1, name: "Food", color: "#f97316", amount: 3000, count: 5 },
    { id: 2, name: "Travel", color: "#0ea5e9", amount: 1000, count: 2 },
  ],
  byPaymentMethod: [{ id: 1, name: "UPI", amount: 3500, count: 6 }, { id: null, name: "", amount: 500, count: 1 }],
  byPaidBy: [{ id: 1, name: "Riju", amount: 4000, count: 7 }],
  monthly: [
    { month: "2026-11", income: 50000, expense: 1200.5, investment: 7000 },
    { month: "2026-12", income: 0, expense: 2900, investment: 0 },
  ],
};

beforeEach(() => {
  vi.spyOn(api, "categories").mockResolvedValue([]);
  vi.spyOn(api, "paymentMethods").mockResolvedValue([]);
  vi.spyOn(api, "participants").mockResolvedValue([]);
  vi.spyOn(api, "listExpenses").mockResolvedValue({ items: [], page: 1, pageSize: 20, totalItems: 0, totalPages: 0, totalAmount: 0 });
  vi.spyOn(api, "summary").mockResolvedValue({ ytd: zero, month: zero, filtered: zero });
  vi.spyOn(api, "analytics").mockResolvedValue(data);
  vi.spyOn(api, "spendSeries").mockResolvedValue({ breakdownType: "EXPENSE", granularity: "day", periods: [], truncated: false, categories: [] });
});
afterEach(() => vi.restoreAllMocks());

function Where() { const l = useLocation(); return <output data-testid="where">{l.pathname + l.search}</output>; }
const renderAt = (path: string) => render(<MemoryRouter initialEntries={[path]}><Signed><App /></Signed><Where /></MemoryRouter>);

describe("analytics page", () => {
  it("defaults to the current month like the expense list", async () => {
    renderAt("/analytics");
    await screen.findByTestId("chart-monthly");
    const range = { dateFrom: monthStartISO(), dateTo: todayISO() };
    expect(api.analytics).toHaveBeenCalledWith(expect.objectContaining(range));
    expect(api.summary).toHaveBeenCalledWith(expect.objectContaining(range), todayISO());
    expect(screen.getByLabelText("From")).toHaveValue(range.dateFrom);
    expect(screen.getByTestId("where")).toHaveTextContent("/analytics?dateFrom=");
  });

  it("shows the three savings panels and the filter bar", async () => {
    renderAt("/analytics?all=1");
    for (const id of ["panel-ytd", "panel-month", "panel-filtered"]) expect(await screen.findByTestId(id)).toBeInTheDocument();
    expect(screen.getByTestId("panel-filtered")).toHaveTextContent("All time");
    for (const l of ["Type", "Category", "Subcategory", "From", "To", "Payment method", "Paid by"]) expect(screen.getByLabelText(l)).toBeInTheDocument();
  });

  it("draws the monthly trend, the category donut and the bar lists", async () => {
    renderAt("/analytics?all=1");
    const monthly = await screen.findByTestId("chart-monthly");
    expect(within(monthly).getByRole("img").getAttribute("aria-label")).toMatch(/Nov 26: income ₹50,000.00, expenses ₹1,200.50, investments ₹7,000.00/);
    expect(monthly.querySelectorAll("rect").length).toBe(4); // zero-height bars are skipped (Dec income/investment)

    const donut = screen.getByTestId("chart-donut");
    expect(donut.querySelectorAll("circle")).toHaveLength(2);
    expect(within(donut).getByText("Food")).toBeInTheDocument();
    expect(within(donut).getByText("75%")).toBeInTheDocument(); // 3000 of 4000
    expect(within(donut).getByText("25%")).toBeInTheDocument();

    expect(screen.getByRole("heading", { name: /Spending by category/ })).toBeInTheDocument();
    const methods = screen.getByRole("list", { name: "Spending by payment method" });
    expect(within(methods).getByText("UPI")).toBeInTheDocument();
    expect(within(methods).getByText("Not specified")).toBeInTheDocument(); // null id, empty name
    expect(within(screen.getByRole("list", { name: "Spending by who paid" })).getByText("Riju")).toBeInTheDocument();
  });

  it("labels the breakdowns after the type filter", async () => {
    vi.mocked(api.analytics).mockResolvedValue({ ...data, breakdownType: "INCOME" });
    renderAt("/analytics?categoryType=INCOME");
    expect(await screen.findByRole("heading", { name: /Income by category/ })).toBeInTheDocument();
    expect(api.analytics).toHaveBeenCalledWith(expect.objectContaining({ categoryType: "INCOME" }));
  });

  it("refetches when a filter changes", async () => {
    vi.spyOn(api, "categories").mockResolvedValue([{ id: 1, name: "Food", color: "#f97316", type: "EXPENSE", subcategories: [] }]);
    renderAt("/analytics?all=1");
    await screen.findByTestId("chart-monthly");
    await userEvent.selectOptions(screen.getByLabelText("Category"), "1");
    await waitFor(() => expect(api.analytics).toHaveBeenLastCalledWith(expect.objectContaining({ categoryId: "1" })));
    expect(api.summary).toHaveBeenLastCalledWith(expect.objectContaining({ categoryId: "1" }), expect.any(String));
  });

  it("explains an empty result and a type with no entries", async () => {
    vi.mocked(api.analytics).mockResolvedValue({ breakdownType: "EXPENSE", byCategory: [], byPaymentMethod: [], byPaidBy: [], monthly: [] });
    renderAt("/analytics?all=1");
    expect(await screen.findByText("Nothing to chart for these filters.")).toBeInTheDocument();
    expect(screen.queryByTestId("chart-monthly")).toBeNull();
  });

  it("collapses small slices into Other", async () => {
    const many = Array.from({ length: 9 }, (_, i) => ({ id: i + 1, name: `Cat ${i + 1}`, amount: 100 - i, count: 1 }));
    vi.mocked(api.analytics).mockResolvedValue({ ...data, byCategory: many });
    renderAt("/analytics?all=1");
    const donut = await screen.findByTestId("chart-donut");
    expect(donut.querySelectorAll("circle")).toHaveLength(7); // 6 + Other
    expect(within(donut).getByText("Other (3)")).toBeInTheDocument();
  });

  it("shows an error when the data cannot be loaded", async () => {
    vi.mocked(api.analytics).mockRejectedValue(new Error("Cannot reach the server."));
    renderAt("/analytics?all=1");
    expect(await screen.findByText(/Cannot reach the server/)).toBeInTheDocument();
  });
});

describe("filters are shared between Expenses and Analytics", () => {
  it("the Analytics link carries the filters from the Expenses page, and back again", async () => {
    renderAt("/?categoryType=INCOME&dateFrom=2026-01-01&dateTo=2026-01-31&page=3");
    await screen.findByLabelText("Type");
    const link = screen.getByRole("link", { name: "Analytics" });
    expect(link.getAttribute("href")).toBe("/analytics?categoryType=INCOME&dateFrom=2026-01-01&dateTo=2026-01-31"); // no page
    await userEvent.click(link);
    await screen.findByTestId("chart-monthly");
    expect(api.analytics).toHaveBeenLastCalledWith(expect.objectContaining({ categoryType: "INCOME", dateFrom: "2026-01-01", dateTo: "2026-01-31" }));
    expect(screen.getByLabelText("Type")).toHaveValue("INCOME");
    expect(screen.getByLabelText("From")).toHaveValue("2026-01-01");

    await userEvent.click(screen.getByRole("link", { name: "Expenses" }));
    await waitFor(() => expect(screen.getByTestId("where")).toHaveTextContent("/?categoryType=INCOME&dateFrom=2026-01-01&dateTo=2026-01-31"));
    expect(api.listExpenses).toHaveBeenLastCalledWith(expect.objectContaining({ categoryType: "INCOME", dateFrom: "2026-01-01" }));
  });

  it("changes made on Analytics show up on the Expenses page", async () => {
    vi.spyOn(api, "paymentMethods").mockResolvedValue([{ id: 4, name: "Diners", isActive: true } as never]);
    renderAt("/analytics?all=1");
    await screen.findByTestId("chart-monthly");
    await userEvent.selectOptions(screen.getByLabelText("Payment method"), "4");
    await userEvent.click(screen.getByRole("link", { name: "Expenses" }));
    await waitFor(() => expect(api.listExpenses).toHaveBeenLastCalledWith(expect.objectContaining({ paymentMethodId: "4" })));
  });

  it("an all-time choice is carried too", async () => {
    renderAt("/?all=1");
    await screen.findByLabelText("Type");
    expect(screen.getByRole("link", { name: "Analytics" }).getAttribute("href")).toBe("/analytics?all=1");
  });

  it("keeps the last filters while visiting other pages", async () => {
    renderAt("/?categoryId=2&dateFrom=2026-02-01");
    await screen.findByLabelText("Type");
    await userEvent.click(screen.getByRole("link", { name: "Categories" }));
    expect(screen.getByRole("link", { name: "Analytics" }).getAttribute("href")).toBe("/analytics?categoryId=2&dateFrom=2026-02-01");
  });
});
