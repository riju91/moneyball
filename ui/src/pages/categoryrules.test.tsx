import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import App from "../App";
import { Signed, participantMe } from "../test/user";
import { api, ApiError } from "../api";
import type { Category, CategoryRule } from "../types";

const categories: Category[] = [
  { id: 1, name: "Food", color: "#f97316", type: "EXPENSE", subcategories: [{ id: 10, categoryId: 1, name: "Dining" }, { id: 11, categoryId: 1, name: "Groceries" }] },
  { id: 2, name: "Transport", color: "#0ea5e9", type: "EXPENSE", subcategories: [{ id: 20, categoryId: 2, name: "Fuel" }] },
  { id: 3, name: "Salary", color: "#16a34a", type: "INCOME", subcategories: [] },
];

const rule = (over: Partial<CategoryRule> = {}): CategoryRule => ({
  id: 1, position: 1, keywords: ["swiggy", "zomato"], categoryId: 1, categoryName: "Food", categoryType: "EXPENSE",
  subcategoryId: 10, subcategoryName: "Dining", merchant: "", anywhere: false, direction: "SPENT", ...over,
});
const rules: CategoryRule[] = [
  rule(),
  rule({ id: 2, position: 2, keywords: ["acme payroll"], categoryId: 3, categoryName: "Salary", categoryType: "INCOME", subcategoryId: null, subcategoryName: "", anywhere: true, direction: "RECEIVED" }),
  rule({ id: 3, position: 3, keywords: ["petrol"], categoryId: 2, categoryName: "Transport", subcategoryId: 20, subcategoryName: "Fuel", merchant: "Fuel stop" }),
];

const renderPage = (me = participantMe) =>
  render(<MemoryRouter initialEntries={["/category-rules"]}><Signed me={me}><App /></Signed></MemoryRouter>);

beforeEach(() => {
  vi.spyOn(api, "categories").mockResolvedValue(structuredClone(categories));
  vi.spyOn(api, "categoryRules").mockResolvedValue(structuredClone(rules));
  vi.spyOn(api, "pendingDraftCount").mockResolvedValue(0);
  vi.spyOn(window, "confirm").mockReturnValue(true);
});
afterEach(() => vi.restoreAllMocks());

describe("category rules page", () => {
  it("lists the rules in the order they are tried, with what each one does", async () => {
    renderPage();
    const list = await screen.findByRole("region", { name: "Category rules" });
    const items = within(list).getAllByRole("listitem");
    expect(items).toHaveLength(3);
    expect(items[0]).toHaveTextContent("swiggy, zomato");
    expect(items[0]).toHaveTextContent("Food › Dining");
    expect(items[1]).toHaveTextContent("acme payroll");
    expect(items[1]).toHaveTextContent("Money received");
    expect(items[1]).toHaveTextContent("anywhere in the text");
    expect(items[2]).toHaveTextContent('shown as "Fuel stop"');
  });

  it("is open to every participant and has its own navigation link", async () => {
    renderPage(participantMe);
    expect(await screen.findByRole("link", { name: "Rules" })).toBeInTheDocument();
    expect(await screen.findByText("acme payroll")).toBeInTheDocument();
  });

  it("explains an empty list and points to the categories when there are none", async () => {
    vi.spyOn(api, "categoryRules").mockResolvedValue([]);
    const { unmount } = renderPage();
    expect(await screen.findByText(/No rules yet/)).toBeInTheDocument();
    unmount();
    vi.spyOn(api, "categories").mockResolvedValue([]);
    renderPage();
    expect(await screen.findByText(/Add a category on the Categories page first/)).toBeInTheDocument();
  });

  it("offers only the chosen category's subcategories, after a category is chosen", async () => {
    renderPage();
    const form = await screen.findByRole("form", { name: "New rule" });
    const sub = within(form).getByLabelText("Subcategory");
    expect(sub).toBeDisabled();
    await userEvent.selectOptions(within(form).getByLabelText("Category"), "Food (Expense)");
    expect(sub).toBeEnabled();
    expect(within(sub).getAllByRole("option").map((o) => o.textContent)).toEqual(["Any / none", "Dining", "Groceries"]);
    await userEvent.selectOptions(within(form).getByLabelText("Category"), "Transport (Expense)");
    expect(within(sub).getAllByRole("option").map((o) => o.textContent)).toEqual(["Any / none", "Fuel"]);
  });

  it("adds a rule with trimmed words", async () => {
    const create = vi.spyOn(api, "createCategoryRule").mockResolvedValue(rule({ id: 9 }));
    renderPage();
    const form = await screen.findByRole("form", { name: "New rule" });
    await userEvent.type(within(form).getByLabelText(/When the payee contains/), "  big basket , bigbasket,, ");
    await userEvent.selectOptions(within(form).getByLabelText("Category"), "Food (Expense)");
    await userEvent.selectOptions(within(form).getByLabelText("Subcategory"), "Groceries");
    await userEvent.type(within(form).getByLabelText(/Name to show/), " Big Basket ");
    await userEvent.click(within(form).getByLabelText(/Also look in the rest/));
    await userEvent.click(within(form).getByRole("button", { name: "Add rule" }));
    await waitFor(() => expect(create).toHaveBeenCalledWith({ keywords: ["big basket", "bigbasket"], categoryId: 1, subcategoryId: 11, merchant: "Big Basket", anywhere: true }));
    expect(await screen.findByText("Rule added")).toBeInTheDocument();
  });

  it("does not call the server for a rule with no words or no category", async () => {
    const create = vi.spyOn(api, "createCategoryRule");
    renderPage();
    const form = await screen.findByRole("form", { name: "New rule" });
    await userEvent.click(within(form).getByRole("button", { name: "Add rule" }));
    expect(await within(form).findByRole("alert")).toHaveTextContent("Add at least one word");
    await userEvent.type(within(form).getByLabelText(/When the payee contains/), "uber");
    await userEvent.click(within(form).getByRole("button", { name: "Add rule" }));
    expect(await within(form).findByRole("alert")).toHaveTextContent("Choose a category");
    expect(create).not.toHaveBeenCalled();
  });

  it("shows the server's reason when a rule is refused", async () => {
    vi.spyOn(api, "createCategoryRule").mockRejectedValue(new ApiError(400, "validation failed", { keywords: "a rule can have at most 20 words" }));
    renderPage();
    const form = await screen.findByRole("form", { name: "New rule" });
    await userEvent.type(within(form).getByLabelText(/When the payee contains/), "a");
    await userEvent.selectOptions(within(form).getByLabelText("Category"), "Food (Expense)");
    await userEvent.click(within(form).getByRole("button", { name: "Add rule" }));
    expect(await screen.findByText(/at most 20 words/)).toBeInTheDocument();
    expect(within(form).getByLabelText(/When the payee contains/)).toHaveValue("a"); // nothing typed is lost
  });

  it("edits a rule in place, starting from what it has", async () => {
    const update = vi.spyOn(api, "updateCategoryRule").mockResolvedValue(rule());
    renderPage();
    await userEvent.click(await screen.findByRole("button", { name: "Edit rule 3" }));
    const form = screen.getByRole("form", { name: "Edit rule 3" });
    expect(within(form).getByLabelText(/When the payee contains/)).toHaveValue("petrol");
    expect(within(form).getByLabelText("Category")).toHaveValue("2");
    expect(within(form).getByLabelText("Subcategory")).toHaveValue("20");
    expect(within(form).getByLabelText(/Name to show/)).toHaveValue("Fuel stop");
    await userEvent.clear(within(form).getByLabelText(/When the payee contains/));
    await userEvent.type(within(form).getByLabelText(/When the payee contains/), "petrol, diesel");
    await userEvent.selectOptions(within(form).getByLabelText("Subcategory"), "Any / none");
    await userEvent.click(within(form).getByRole("button", { name: "Save" }));
    await waitFor(() => expect(update).toHaveBeenCalledWith(3, { keywords: ["petrol", "diesel"], categoryId: 2, subcategoryId: null, merchant: "Fuel stop", anywhere: false }));
    await waitFor(() => expect(screen.queryByRole("form", { name: "Edit rule 3" })).toBeNull());
  });

  it("cancelling an edit changes nothing", async () => {
    const update = vi.spyOn(api, "updateCategoryRule");
    renderPage();
    await userEvent.click(await screen.findByRole("button", { name: "Edit rule 1" }));
    await userEvent.click(within(screen.getByRole("form", { name: "Edit rule 1" })).getByRole("button", { name: "Cancel" }));
    expect(screen.queryByRole("form", { name: "Edit rule 1" })).toBeNull();
    expect(update).not.toHaveBeenCalled();
  });

  it("deletes a rule only after confirmation", async () => {
    const del = vi.spyOn(api, "deleteCategoryRule").mockResolvedValue(undefined);
    (window.confirm as ReturnType<typeof vi.fn>).mockReturnValueOnce(false);
    renderPage();
    await userEvent.click(await screen.findByRole("button", { name: "Delete rule 2" }));
    expect(del).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole("button", { name: "Delete rule 2" }));
    await waitFor(() => expect(del).toHaveBeenCalledWith(2));
    expect(await screen.findByText("Rule deleted")).toBeInTheDocument();
  });

  it("moves a rule up or down by sending every id in the new order", async () => {
    const reorder = vi.spyOn(api, "reorderCategoryRules").mockImplementation(async (ids) => ids.map((id) => rules.find((r) => r.id === id)!));
    renderPage();
    await userEvent.click(await screen.findByRole("button", { name: "Move rule 1 down" }));
    await waitFor(() => expect(reorder).toHaveBeenCalledWith([2, 1, 3]));
    // the list shows the new order at once
    await waitFor(() => expect(within(screen.getByRole("region", { name: "Category rules" })).getAllByRole("listitem")[0]).toHaveTextContent("acme payroll"));
    await userEvent.click(screen.getByRole("button", { name: "Move rule 3 up" }));
    await waitFor(() => expect(reorder).toHaveBeenLastCalledWith([2, 3, 1]));
  });

  it("cannot move the first rule up or the last one down", async () => {
    renderPage();
    expect(await screen.findByRole("button", { name: "Move rule 1 up" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Move rule 3 down" })).toBeDisabled();
  });

  it("reloads the list when the rules changed elsewhere and the move was refused", async () => {
    vi.spyOn(api, "reorderCategoryRules").mockRejectedValue(new ApiError(409, "the rules changed since you loaded them: reload the page and try again"));
    const load = vi.mocked(api.categoryRules);
    renderPage();
    await userEvent.click(await screen.findByRole("button", { name: "Move rule 1 down" }));
    expect(await screen.findByText(/rules changed since you loaded them/)).toBeInTheDocument();
    await waitFor(() => expect(load.mock.calls.length).toBeGreaterThanOrEqual(2));
  });
});
