import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, useLocation } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import App from "../App";
import { Signed } from "../test/user";
import { api } from "../api";
import { monthStartISO, todayISO } from "../format";
import type { SpendSeries } from "../types";

const zero = { income: 0, expense: 0, investment: 0, savings: 0 };
const series: SpendSeries = {
  breakdownType: "EXPENSE",
  granularity: "day",
  truncated: false,
  periods: ["2026-12-27", "2026-12-28", "2026-12-29"],
  categories: [
    { id: 1, name: "Food", color: "#f97316", total: 385.5, series: [100, 250.5, 35], subcategories: [
      { id: 10, name: "Groceries", total: 335.5, series: [100, 200.5, 35] },
      { id: 11, name: "Dining", total: 50, series: [0, 50, 0] },
    ] },
    { id: 2, name: "Travel", color: "#0ea5e9", total: 900, series: [0, 900, 0], subcategories: [
      { id: 20, name: "Flights", total: 900, series: [0, 900, 0] },
    ] },
  ],
};

beforeEach(() => {
  vi.spyOn(api, "categories").mockResolvedValue([]);
  vi.spyOn(api, "paymentMethods").mockResolvedValue([]);
  vi.spyOn(api, "participants").mockResolvedValue([]);
  vi.spyOn(api, "summary").mockResolvedValue({ ytd: zero, month: zero, filtered: zero });
  vi.spyOn(api, "analytics").mockResolvedValue({ breakdownType: "EXPENSE", byCategory: [], byPaymentMethod: [], byPaidBy: [], monthly: [] });
  vi.spyOn(api, "spendSeries").mockResolvedValue(series);
});
afterEach(() => vi.restoreAllMocks());

function Where() { const l = useLocation(); return <output data-testid="where">{l.pathname + l.search}</output>; }
const renderAt = (path: string) => render(<MemoryRouter initialEntries={[path]}><Signed><App /></Signed><Where /></MemoryRouter>);

describe("spend over time", () => {
  it("asks for daily spend with the page's filters, the current month by default", async () => {
    renderAt("/analytics");
    await screen.findByLabelText("Food by day");
    expect(api.spendSeries).toHaveBeenCalledWith(expect.objectContaining({ dateFrom: monthStartISO(), dateTo: todayISO() }), "day");
    expect(screen.getByRole("button", { name: "Daily" })).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByRole("button", { name: "Weekly" })).toHaveAttribute("aria-pressed", "false");
  });

  it("draws a chart per category with its total, and lists the subcategories of a split one", async () => {
    renderAt("/analytics?all=1");
    const food = await screen.findByLabelText("Food by day");
    expect(within(food).getByText("₹385.50")).toBeInTheDocument();
    expect(within(food).getByTestId("chart-series-1").querySelector("svg")!.getAttribute("aria-label"))
      .toMatch(/Food spending by day\. 27 Dec 2026: ₹100\.00; 28 Dec 2026: ₹250\.50; 29 Dec 2026: ₹35\.00/);
    const legend = within(food).getByRole("list", { name: "Food subcategories" });
    expect(within(legend).getByText("Groceries")).toBeInTheDocument();
    expect(within(legend).getByText("₹335.50")).toBeInTheDocument();
    expect(within(legend).getByText("Dining")).toBeInTheDocument();
    // one block per subcategory and day that has spend, each with its own tooltip
    expect(within(food).getByText("28 Dec 2026 · Dining: ₹50.00")).toBeInTheDocument();

    const travel = screen.getByLabelText("Travel by day");
    expect(within(travel).getByText("₹900.00")).toBeInTheDocument();
    expect(within(travel).queryByRole("list", { name: /subcategories/ })).not.toBeInTheDocument(); // one subcategory: no legend needed
  });

  it("switches to weekly and monthly, keeping the choice in the URL", async () => {
    const user = userEvent.setup();
    renderAt("/analytics?all=1");
    await screen.findByLabelText("Food by day");

    vi.mocked(api.spendSeries).mockResolvedValue({ ...series, granularity: "week", periods: ["2026-12-21", "2026-12-28"],
      categories: [{ id: 1, name: "Food", color: "#f97316", total: 385.5, series: [100, 285.5] }] });
    await user.click(screen.getByRole("button", { name: "Weekly" }));
    await screen.findByLabelText("Food by week");
    expect(api.spendSeries).toHaveBeenLastCalledWith(expect.any(Object), "week");
    expect(screen.getByTestId("where")).toHaveTextContent("granularity=week");
    expect(screen.getByRole("button", { name: "Weekly" })).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByText("Week of 28 Dec 2026 · Food: ₹285.50")).toBeInTheDocument(); // no subcategories: one block for the category

    vi.mocked(api.spendSeries).mockResolvedValue({ ...series, granularity: "month" });
    await user.click(screen.getByRole("button", { name: "Monthly" }));
    await screen.findByLabelText("Food by month");
    expect(screen.getByTestId("where")).toHaveTextContent("granularity=month");

    await user.click(screen.getByRole("button", { name: "Daily" }));
    await waitFor(() => expect(screen.getByTestId("where")).not.toHaveTextContent("granularity"));
  });

  it("opens on the period named in the URL and keeps the filters when it changes", async () => {
    const user = userEvent.setup();
    renderAt("/analytics?categoryType=INCOME&granularity=month");
    await screen.findByLabelText("Food by month");
    expect(api.spendSeries).toHaveBeenCalledWith(expect.objectContaining({ categoryType: "INCOME" }), "month");
    await user.click(screen.getByRole("button", { name: "Weekly" }));
    expect(screen.getByTestId("where")).toHaveTextContent("categoryType=INCOME");
    expect(screen.getByTestId("where")).toHaveTextContent("granularity=week");
  });

  it("names what it shows after the category type", async () => {
    vi.mocked(api.spendSeries).mockResolvedValue({ ...series, breakdownType: "INVESTMENT" });
    renderAt("/analytics?categoryType=INVESTMENT");
    expect(await screen.findByRole("heading", { name: "Investments over time" })).toBeInTheDocument();
  });

  it("says when nothing was spent", async () => {
    vi.mocked(api.spendSeries).mockResolvedValue({ ...series, periods: [], categories: [] });
    renderAt("/analytics?all=1");
    expect(await screen.findByText("No spending entries for these filters.")).toBeInTheDocument();
  });

  it("says when only the latest periods are shown", async () => {
    vi.mocked(api.spendSeries).mockResolvedValue({ ...series, truncated: true });
    renderAt("/analytics?all=1");
    expect(await screen.findByText(/Showing the latest 3 days\. Narrow the date range/)).toBeInTheDocument();
  });

  it("shows an error in its own section and leaves the other charts alone", async () => {
    vi.mocked(api.spendSeries).mockRejectedValue(new Error("the server is asleep"));
    vi.mocked(api.analytics).mockResolvedValue({ breakdownType: "EXPENSE", byCategory: [{ id: 1, name: "Food", color: "#f97316", amount: 3000, count: 5 }],
      byPaymentMethod: [], byPaidBy: [], monthly: [{ month: "2026-12", income: 0, expense: 3000, investment: 0 }] });
    renderAt("/analytics?all=1");
    expect(await screen.findByText(/the server is asleep/)).toBeInTheDocument();
    expect(await screen.findByTestId("chart-monthly")).toBeInTheDocument();
  });
});
