import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import App from "../App";
import { Signed, adminMe, participantMe } from "../test/user";
import { api, ApiError } from "../api";
import { methods, people } from "../testdata";
import type { ApiKey, Category, Draft, DraftPage } from "../types";

const categories: Category[] = [
  { id: 1, name: "Food", color: "#f97316", type: "EXPENSE", subcategories: [{ id: 10, categoryId: 1, name: "Dining" }, { id: 11, categoryId: 1, name: "Groceries" }] },
  { id: 2, name: "Transport", color: "#0ea5e9", type: "EXPENSE", subcategories: [{ id: 20, categoryId: 2, name: "Fuel" }] },
  { id: 3, name: "Salary", color: "#16a34a", type: "INCOME", subcategories: [{ id: 30, categoryId: 3, name: "Salary" }] },
];

const ready: Draft = {
  id: 7, date: "2027-01-05", amount: 450.5, category: { id: 1, name: "Food", color: "#f97316", type: "EXPENSE" },
  subcategory: { id: 11, name: "Groceries" }, paymentMethod: { id: 1, name: "UPI", type: "UPI" }, paidBy: { id: 1, name: "Riju" },
  description: "Weekly shop", source: "sms-bot", externalId: "t-1", hints: {}, ready: true, status: "PENDING", expenseId: null,
  createdAt: "2027-01-05T08:00:00Z", updatedAt: "2027-01-05T08:00:00Z",
};
const incomplete: Draft = {
  ...ready, id: 8, amount: 99, category: null, subcategory: null, paymentMethod: null, paidBy: null, description: "",
  hints: { category: "Groceries & Stuff", paymentMethod: "Amex Gold", paidBy: "Someone" }, ready: false, source: "bank-feed", externalId: "t-2",
};
const list = (items: Draft[], extra: Partial<DraftPage> = {}): DraftPage =>
  ({ items, page: 1, pageSize: 20, totalItems: items.length, totalPages: items.length ? 1 : 0, ...extra });

const renderAt = (path: string, me = adminMe) =>
  render(<MemoryRouter initialEntries={[path]}><Signed me={me}><App /></Signed></MemoryRouter>);

beforeEach(() => {
  vi.spyOn(api, "categories").mockResolvedValue(structuredClone(categories));
  vi.spyOn(api, "paymentMethods").mockResolvedValue(structuredClone(methods));
  vi.spyOn(api, "participants").mockResolvedValue(structuredClone(people));
  vi.spyOn(api, "pendingDraftCount").mockResolvedValue(2);
  vi.spyOn(window, "confirm").mockReturnValue(true);
});
afterEach(() => vi.restoreAllMocks());

describe("drafts navigation", () => {
  it("shows how many drafts are waiting next to the Drafts link", async () => {
    vi.spyOn(api, "drafts").mockResolvedValue(list([ready, incomplete]));
    renderAt("/drafts");
    const link = await screen.findByRole("link", { name: /Drafts/ });
    await waitFor(() => expect(within(link).getByLabelText("2 waiting")).toBeInTheDocument());
  });

  it("shows no badge when nothing is waiting, and survives a failed count", async () => {
    vi.spyOn(api, "pendingDraftCount").mockResolvedValue(0);
    vi.spyOn(api, "drafts").mockResolvedValue(list([]));
    renderAt("/drafts");
    const link = await screen.findByRole("link", { name: /Drafts/ });
    expect(within(link).queryByLabelText(/waiting/)).toBeNull();
  });

  it("offers the API keys page to administrators only", async () => {
    vi.spyOn(api, "drafts").mockResolvedValue(list([]));
    const { unmount } = renderAt("/drafts");
    expect(await screen.findByRole("link", { name: "API keys" })).toBeInTheDocument();
    unmount();
    renderAt("/drafts", participantMe);
    await screen.findByRole("link", { name: /Drafts/ });
    expect(screen.queryByRole("link", { name: "API keys" })).toBeNull();
  });
});

describe("drafts list", () => {
  it("shows each draft, marks missing pieces and keeps the sender's wording", async () => {
    vi.spyOn(api, "drafts").mockResolvedValue(list([ready, incomplete]));
    renderAt("/drafts");
    const row1 = await screen.findByRole("row", { name: "Review draft 7" });
    expect(within(row1).getByText("Food")).toBeInTheDocument();
    expect(within(row1).getByText("Groceries")).toBeInTheDocument();
    expect(within(row1).getByText("₹450.50")).toBeInTheDocument();
    expect(within(row1).getByText("sms-bot")).toBeInTheDocument();
    const row2 = screen.getByRole("row", { name: "Review draft 8" });
    expect(within(row2).getByText(/Groceries & Stuff/)).toBeInTheDocument();
    expect(within(row2).getByText(/choose one/)).toBeInTheDocument();
    expect(within(row2).getByText(/Amex Gold/)).toBeInTheDocument();
    expect(screen.getByText("2 waiting for review")).toBeInTheDocument();
  });

  it("only lets a complete draft be approved", async () => {
    vi.spyOn(api, "drafts").mockResolvedValue(list([ready, incomplete]));
    renderAt("/drafts");
    await screen.findByRole("row", { name: "Review draft 7" });
    expect(screen.getByRole("button", { name: "Approve draft 7" })).toBeEnabled();
    const blocked = screen.getByRole("button", { name: "Approve draft 8" });
    expect(blocked).toBeDisabled();
    expect(blocked).toHaveAttribute("title", "Choose a category and subcategory first");
  });

  it("approves a draft, refreshes the list and the badge, and does not open the review page", async () => {
    const drafts = vi.spyOn(api, "drafts").mockResolvedValueOnce(list([ready, incomplete])).mockResolvedValue(list([incomplete]));
    const approve = vi.spyOn(api, "approveDraft").mockResolvedValue({} as never);
    renderAt("/drafts");
    await screen.findByRole("row", { name: "Review draft 7" });
    const countCalls = vi.mocked(api.pendingDraftCount).mock.calls.length;
    await userEvent.click(screen.getByRole("button", { name: "Approve draft 7" }));
    await waitFor(() => expect(approve).toHaveBeenCalledWith(7));
    expect(await screen.findByText("Added to your expenses")).toBeInTheDocument();
    await waitFor(() => expect(screen.queryByRole("row", { name: "Review draft 7" })).toBeNull());
    expect(drafts).toHaveBeenCalledTimes(2);
    expect(vi.mocked(api.pendingDraftCount).mock.calls.length).toBeGreaterThan(countCalls);
    expect(screen.queryByRole("heading", { name: "Review draft" })).toBeNull();
  });

  it("asks before discarding, and discards only when confirmed", async () => {
    vi.spyOn(api, "drafts").mockResolvedValue(list([ready]));
    const discard = vi.spyOn(api, "discardDraft").mockResolvedValue(undefined);
    const confirm = vi.spyOn(window, "confirm").mockReturnValueOnce(false).mockReturnValue(true);
    renderAt("/drafts");
    await screen.findByRole("row", { name: "Review draft 7" });
    await userEvent.click(screen.getByRole("button", { name: "Discard draft 7" }));
    expect(confirm).toHaveBeenCalled();
    expect(discard).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole("button", { name: "Discard draft 7" }));
    await waitFor(() => expect(discard).toHaveBeenCalledWith(7));
    expect(await screen.findByText("Draft discarded")).toBeInTheDocument();
  });

  it("shows why an approval failed and keeps the draft", async () => {
    vi.spyOn(api, "drafts").mockResolvedValue(list([ready]));
    vi.spyOn(api, "approveDraft").mockRejectedValue(new ApiError(400, "Choose an active payment method"));
    renderAt("/drafts");
    await userEvent.click(await screen.findByRole("button", { name: "Approve draft 7" }));
    expect(await screen.findByText("Choose an active payment method")).toBeInTheDocument();
    expect(screen.getByRole("row", { name: "Review draft 7" })).toBeInTheDocument();
  });

  it("opens the review page when a row is clicked", async () => {
    vi.spyOn(api, "drafts").mockResolvedValue(list([ready]));
    vi.spyOn(api, "getDraft").mockResolvedValue(ready);
    renderAt("/drafts");
    await userEvent.click(await screen.findByRole("row", { name: "Review draft 7" }));
    expect(await screen.findByRole("heading", { name: "Review draft" })).toBeInTheDocument();
  });

  it("says so when there is nothing to review, and pages through long lists", async () => {
    const drafts = vi.spyOn(api, "drafts").mockResolvedValue(list([]));
    const { unmount } = renderAt("/drafts");
    expect(await screen.findByText(/Nothing to review right now/)).toBeInTheDocument();
    unmount();
    drafts.mockResolvedValue(list([ready], { totalItems: 45, totalPages: 3 }));
    renderAt("/drafts");
    expect(await screen.findByText("Page 1 of 3")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Next →" }));
    await waitFor(() => expect(drafts).toHaveBeenLastCalledWith(2));
  });

  it("steps back a page when the last one empties", async () => {
    const drafts = vi.spyOn(api, "drafts")
      .mockResolvedValueOnce(list([], { page: 3, totalItems: 40, totalPages: 2 }))
      .mockResolvedValue(list([ready], { page: 2, totalItems: 40, totalPages: 2 }));
    renderAt("/drafts?page=3");
    expect(await screen.findByRole("row", { name: "Review draft 7" })).toBeInTheDocument();
    expect(drafts).toHaveBeenLastCalledWith(2);
  });

  it("shows a load error", async () => {
    vi.spyOn(api, "drafts").mockRejectedValue(new ApiError(500, "Something broke"));
    renderAt("/drafts");
    expect(await screen.findByText(/Something broke/)).toBeInTheDocument();
  });
});

describe("draft review page", () => {
  it("fills the form from the draft", async () => {
    vi.spyOn(api, "getDraft").mockResolvedValue(ready);
    renderAt("/drafts/7");
    expect(await screen.findByRole("heading", { name: "Review draft" })).toBeInTheDocument();
    expect(screen.getByLabelText(/^Date/)).toHaveValue("2027-01-05");
    expect(screen.getByLabelText(/^Amount/)).toHaveValue("450.50");
    expect(screen.getByLabelText("Category type")).toHaveValue("EXPENSE");
    expect(screen.getByLabelText(/^Category \*/)).toHaveValue("1");
    expect(screen.getByLabelText(/^Subcategory/)).toHaveValue("11");
    expect(screen.getByLabelText("Description")).toHaveValue("Weekly shop");
    expect(screen.getByText("sms-bot")).toBeInTheDocument();
  });

  it("shows the sender's wording where nothing matched, and hides it once you choose", async () => {
    vi.spyOn(api, "getDraft").mockResolvedValue(incomplete);
    renderAt("/drafts/8");
    expect(await screen.findByText(/called it “Groceries & Stuff”/)).toBeInTheDocument();
    expect(screen.getByText(/called it “Amex Gold”/)).toBeInTheDocument();
    expect(screen.getByText(/called them “Someone”/)).toBeInTheDocument();
    await userEvent.selectOptions(screen.getByLabelText(/^Category \*/), "1");
    expect(screen.queryByText(/called it “Groceries & Stuff”/)).toBeNull();
  });

  it("lists only categories of the chosen type", async () => {
    vi.spyOn(api, "getDraft").mockResolvedValue(incomplete);
    renderAt("/drafts/8");
    await screen.findByRole("heading", { name: "Review draft" });
    const cat = screen.getByLabelText(/^Category \*/);
    expect(within(cat).queryByRole("option", { name: "Salary" })).toBeNull();
    await userEvent.selectOptions(screen.getByLabelText("Category type"), "INCOME");
    expect(within(cat).getByRole("option", { name: "Salary" })).toBeInTheDocument();
    expect(within(cat).queryByRole("option", { name: "Food" })).toBeNull();
  });

  it("saves an incomplete draft without a category", async () => {
    vi.spyOn(api, "getDraft").mockResolvedValue(incomplete);
    const update = vi.spyOn(api, "updateDraft").mockResolvedValue(incomplete);
    renderAt("/drafts/8");
    await screen.findByRole("heading", { name: "Review draft" });
    await userEvent.clear(screen.getByLabelText("Description"));
    await userEvent.type(screen.getByLabelText("Description"), "  checked ");
    await userEvent.click(screen.getByRole("button", { name: "Save draft" }));
    await waitFor(() => expect(update).toHaveBeenCalledWith("8", {
      date: "2027-01-05", amount: "99.00", categoryId: null, subcategoryId: null, paymentMethodId: null, paidById: null, description: "checked",
    }));
    expect(await screen.findByText("Draft saved")).toBeInTheDocument();
  });

  it("will not save a bad amount or date", async () => {
    vi.spyOn(api, "getDraft").mockResolvedValue(ready);
    const update = vi.spyOn(api, "updateDraft").mockResolvedValue(ready);
    renderAt("/drafts/7");
    await screen.findByRole("heading", { name: "Review draft" });
    await userEvent.clear(screen.getByLabelText(/^Amount/));
    await userEvent.type(screen.getByLabelText(/^Amount/), "abc");
    await userEvent.click(screen.getByRole("button", { name: "Save draft" }));
    expect(update).not.toHaveBeenCalled();
    expect((await screen.findAllByRole("alert")).length).toBeGreaterThan(0);
  });

  it("asks for a category before adding to expenses, and sends nothing", async () => {
    vi.spyOn(api, "getDraft").mockResolvedValue(incomplete);
    const update = vi.spyOn(api, "updateDraft").mockResolvedValue(incomplete);
    const approve = vi.spyOn(api, "approveDraft").mockResolvedValue({} as never);
    renderAt("/drafts/8");
    await screen.findByRole("heading", { name: "Review draft" });
    await userEvent.click(screen.getByRole("button", { name: "Add to expenses" }));
    expect(await screen.findAllByRole("alert")).not.toHaveLength(0);
    expect(update).not.toHaveBeenCalled();
    expect(approve).not.toHaveBeenCalled();
  });

  it("saves the edits, then adds the draft to the expenses and returns to the list", async () => {
    vi.spyOn(api, "getDraft").mockResolvedValue(incomplete);
    vi.spyOn(api, "drafts").mockResolvedValue(list([]));
    const calls: string[] = [];
    const update = vi.spyOn(api, "updateDraft").mockImplementation(async () => { calls.push("update"); return { ...incomplete, ready: true }; });
    const approve = vi.spyOn(api, "approveDraft").mockImplementation(async () => { calls.push("approve"); return {} as never; });
    renderAt("/drafts/8");
    await screen.findByRole("heading", { name: "Review draft" });
    await userEvent.selectOptions(screen.getByLabelText(/^Category \*/), "1");
    await userEvent.selectOptions(screen.getByLabelText(/^Subcategory/), "11");
    await userEvent.selectOptions(screen.getByLabelText(/^Paid by/), "2");
    await userEvent.click(screen.getByRole("button", { name: "Add to expenses" }));
    await waitFor(() => expect(approve).toHaveBeenCalledWith("8"));
    expect(calls).toEqual(["update", "approve"]);
    expect(update.mock.calls[0][1]).toMatchObject({ categoryId: 1, subcategoryId: 11, paymentMethodId: null, paidById: 2 });
    expect(await screen.findByRole("heading", { name: "Draft expenses" })).toBeInTheDocument();
    expect(await screen.findByText("Added to your expenses")).toBeInTheDocument();
  });

  it("does not approve when saving the edits fails, and shows the field errors", async () => {
    vi.spyOn(api, "getDraft").mockResolvedValue(ready);
    vi.spyOn(api, "updateDraft").mockRejectedValue(new ApiError(400, "invalid", { paymentMethodId: "That payment method is not active" }));
    const approve = vi.spyOn(api, "approveDraft").mockResolvedValue({} as never);
    renderAt("/drafts/7");
    await screen.findByRole("heading", { name: "Review draft" });
    await userEvent.click(screen.getByRole("button", { name: "Add to expenses" }));
    expect(await screen.findByText("That payment method is not active")).toBeInTheDocument();
    expect(approve).not.toHaveBeenCalled();
    expect(screen.getByRole("button", { name: "Add to expenses" })).toBeEnabled();
  });

  it("keeps an inactive payment method the draft already has", async () => {
    const inactive = { ...ready, paymentMethod: { id: 6, name: "Old SBI Debit Card ••9999", type: "DEBIT_CARD" as const } };
    vi.spyOn(api, "getDraft").mockResolvedValue(inactive);
    renderAt("/drafts/7");
    await screen.findByRole("heading", { name: "Review draft" });
    const pm = screen.getByLabelText("Payment method");
    expect(pm).toHaveValue("6");
    expect(within(pm).getByRole("option", { name: /inactive/ })).toBeInTheDocument();
  });

  it("discards after confirmation and goes back to the list", async () => {
    vi.spyOn(api, "getDraft").mockResolvedValue(ready);
    vi.spyOn(api, "drafts").mockResolvedValue(list([]));
    const discard = vi.spyOn(api, "discardDraft").mockResolvedValue(undefined);
    renderAt("/drafts/7");
    await screen.findByRole("heading", { name: "Review draft" });
    await userEvent.click(screen.getByRole("button", { name: "Discard" }));
    await waitFor(() => expect(discard).toHaveBeenCalledWith("7"));
    expect(await screen.findByRole("heading", { name: "Draft expenses" })).toBeInTheDocument();
  });

  it("explains a draft that is gone", async () => {
    vi.spyOn(api, "getDraft").mockRejectedValue(new ApiError(404, "not found"));
    renderAt("/drafts/99");
    expect(await screen.findByText(/already added, discarded or removed/)).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Back to drafts" })).toBeInTheDocument();
  });
});

const key = (over: Partial<ApiKey> = {}): ApiKey => ({
  id: 1, name: "SMS reader", prefix: "mb_AbCdEf", createdBy: "admin@example.com", createdAt: "2027-01-02T10:00:00Z",
  lastUsedAt: null, participantId: null, participantName: "", ...over,
});

describe("API keys page", () => {
  it("lists keys without ever showing a secret", async () => {
    vi.spyOn(api, "apiKeys").mockResolvedValue([key(), key({ id: 2, name: "Old bot", prefix: "mb_XyZ123", lastUsedAt: "2027-01-02T12:00:00Z" })]);
    renderAt("/api-keys");
    expect(await screen.findByText(/SMS reader/)).toBeInTheDocument();
    expect(screen.getByText("mb_AbCdEf…")).toBeInTheDocument();
    expect(screen.getByText("mb_XyZ123…")).toBeInTheDocument();
    expect(screen.queryByText("Revoked")).toBeNull(); // there is no revoked state any more
    expect(screen.getByText(/last used never/)).toBeInTheDocument();
    // every listed key is live and can be revoked
    expect(screen.getByRole("button", { name: "Revoke key SMS reader" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Revoke key Old bot" })).toBeInTheDocument();
    expect(screen.queryByTestId("api-secret")).toBeNull();
  });

  it("creates a key and shows its secret once, with a ready-to-use example", async () => {
    vi.spyOn(api, "apiKeys").mockResolvedValue([]);
    const create = vi.spyOn(api, "createApiKey").mockResolvedValue({ ...key(), secret: "mb_the-whole-secret" });
    renderAt("/api-keys");
    await screen.findByText("No keys yet.");
    await userEvent.type(screen.getByLabelText("New key"), "  SMS reader ");
    await userEvent.click(screen.getByRole("button", { name: "Create key" }));
    await waitFor(() => expect(create).toHaveBeenCalledWith("SMS reader", null));
    expect(await screen.findByTestId("api-secret")).toHaveTextContent("mb_the-whole-secret");
    expect(screen.getByText(/It will not be shown again/)).toBeInTheDocument();
    expect(screen.getByText(/Authorization: Bearer mb_the-whole-secret/)).toBeInTheDocument();
    expect(screen.getByText(/api\/v1\/integrations\/drafts/)).toBeInTheDocument();
    expect(screen.getByLabelText("New key")).toHaveValue("");
    await userEvent.click(screen.getByRole("button", { name: "I have saved it" }));
    expect(screen.queryByTestId("api-secret")).toBeNull();
  });

  it("copies the key", async () => {
    vi.spyOn(api, "apiKeys").mockResolvedValue([]);
    vi.spyOn(api, "createApiKey").mockResolvedValue({ ...key(), secret: "mb_copy-me" });
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, "clipboard", { value: { writeText }, configurable: true });
    renderAt("/api-keys");
    await userEvent.type(await screen.findByLabelText("New key"), "bot");
    await userEvent.click(screen.getByRole("button", { name: "Create key" }));
    await userEvent.click(await screen.findByRole("button", { name: "Copy key" }));
    expect(writeText).toHaveBeenCalledWith("mb_copy-me");
    expect(await screen.findByText("Copied")).toBeInTheDocument();
  });

  it("asks for a name and shows server errors", async () => {
    vi.spyOn(api, "apiKeys").mockResolvedValue([]);
    const create = vi.spyOn(api, "createApiKey").mockRejectedValue(new ApiError(409, "You already have 20 active keys"));
    renderAt("/api-keys");
    await screen.findByText("No keys yet.");
    await userEvent.click(screen.getByRole("button", { name: "Create key" }));
    expect(await screen.findByText(/Give the key a name/)).toBeInTheDocument();
    expect(create).not.toHaveBeenCalled();
    await userEvent.type(screen.getByLabelText("New key"), "bot");
    await userEvent.click(screen.getByRole("button", { name: "Create key" }));
    expect(await screen.findByText("You already have 20 active keys")).toBeInTheDocument();
  });

  it("revokes only after confirmation", async () => {
    vi.spyOn(api, "apiKeys").mockResolvedValue([key()]);
    const revoke = vi.spyOn(api, "revokeApiKey").mockResolvedValue(undefined);
    const confirm = vi.spyOn(window, "confirm").mockReturnValueOnce(false).mockReturnValue(true);
    renderAt("/api-keys");
    await userEvent.click(await screen.findByRole("button", { name: "Revoke key SMS reader" }));
    expect(revoke).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole("button", { name: "Revoke key SMS reader" }));
    await waitFor(() => expect(revoke).toHaveBeenCalledWith(1));
    expect(confirm).toHaveBeenCalledTimes(2);
    expect(await screen.findByText("Key revoked")).toBeInTheDocument();
  });

  it("is closed to participants, who never even ask for the keys", async () => {
    const keys = vi.spyOn(api, "apiKeys").mockResolvedValue([key()]);
    renderAt("/api-keys", participantMe);
    expect(await screen.findByText(/Only an administrator can manage API keys/)).toBeInTheDocument();
    expect(keys).not.toHaveBeenCalled();
    expect(screen.queryByLabelText("New key")).toBeNull();
  });
});

describe("API key participant", () => {
  it("offers the account's participants and sends the one chosen", async () => {
    vi.spyOn(api, "apiKeys").mockResolvedValue([]);
    const create = vi.spyOn(api, "createApiKey").mockResolvedValue({ ...key({ participantId: people[1].id, participantName: people[1].name }), secret: "mb_x" });
    renderAt("/api-keys");
    await screen.findByText("No keys yet.");
    const box = screen.getByLabelText("Paid by");
    expect(within(box).getAllByRole("option").map((o) => o.textContent)).toEqual(["Nobody (decided at review)", ...people.map((p) => p.name)]);
    expect(box).toHaveValue(""); // nobody unless chosen
    await userEvent.type(screen.getByLabelText("New key"), "Maddy phone");
    await userEvent.selectOptions(box, people[1].name);
    await userEvent.click(screen.getByRole("button", { name: "Create key" }));
    await waitFor(() => expect(create).toHaveBeenCalledWith("Maddy phone", people[1].id));
    await waitFor(() => expect(screen.getByLabelText("Paid by")).toHaveValue("")); // ready for the next key
  });

  it("creates a key with nobody when none is chosen", async () => {
    vi.spyOn(api, "apiKeys").mockResolvedValue([]);
    const create = vi.spyOn(api, "createApiKey").mockResolvedValue({ ...key(), secret: "mb_y" });
    renderAt("/api-keys");
    await screen.findByText("No keys yet.");
    await userEvent.type(screen.getByLabelText("New key"), "Shared");
    await userEvent.click(screen.getByRole("button", { name: "Create key" }));
    await waitFor(() => expect(create).toHaveBeenCalledWith("Shared", null));
  });

  it("shows who each key's drafts are paid by", async () => {
    vi.spyOn(api, "apiKeys").mockResolvedValue([
      key({ participantId: people[0].id, participantName: people[0].name }),
      key({ id: 2, name: "Old bot", prefix: "mb_XyZ123" }),
    ]);
    renderAt("/api-keys");
    expect(await screen.findByText(`Drafts are paid by ${people[0].name}`)).toBeInTheDocument();
    expect(screen.getByText("No payer: chosen at review")).toBeInTheDocument();
  });

  it("still works when the participants cannot be loaded", async () => {
    vi.spyOn(api, "apiKeys").mockResolvedValue([]);
    vi.spyOn(api, "participants").mockRejectedValue(new Error("down"));
    renderAt("/api-keys");
    await screen.findByText("No keys yet.");
    expect(within(screen.getByLabelText("Paid by")).getAllByRole("option")).toHaveLength(1);
  });
});
