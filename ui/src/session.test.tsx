import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import App from "./App";
import { api, ApiError } from "./api";
import SessionGate from "./session";
import { adminMe, participantMe } from "./test/user";
import { methods, people } from "./testdata";

function renderGate(path = "/") {
  return render(<MemoryRouter initialEntries={[path]}><SessionGate><App /></SessionGate></MemoryRouter>);
}
function stubData() {
  vi.spyOn(api, "categories").mockResolvedValue([]);
  vi.spyOn(api, "participants").mockResolvedValue(people);
  vi.spyOn(api, "paymentMethods").mockResolvedValue(methods);
  vi.spyOn(api, "listExpenses").mockResolvedValue({ items: [], page: 1, pageSize: 20, totalItems: 0, totalPages: 0, totalAmount: 0 });
}

beforeEach(() => { window.history.replaceState(null, "", "/"); });
afterEach(() => vi.restoreAllMocks());

describe("session gate", () => {
  it("shows the sign-in page, and never the app, when nobody is signed in", async () => {
    vi.spyOn(api, "me").mockRejectedValue(new ApiError(401, "Sign in required"));
    const data = vi.spyOn(api, "categories");
    renderGate();
    expect(await screen.findByRole("link", { name: /Continue with Google/ })).toHaveAttribute("href", "/api/v1/auth/google/login");
    expect(screen.queryByRole("navigation")).toBeNull();
    expect(data).not.toHaveBeenCalled();
    expect(screen.queryByLabelText("Password")).toBeNull(); // no password form any more
  });

  it("sends people back to the page they were on after signing in", async () => {
    vi.spyOn(api, "me").mockRejectedValue(new ApiError(401, "Sign in required"));
    window.history.replaceState(null, "", "/analytics?dateFrom=2026-01-01");
    renderGate("/analytics?dateFrom=2026-01-01");
    const link = await screen.findByRole("link", { name: /Continue with Google/ });
    expect(link.getAttribute("href")).toBe("/api/v1/auth/google/login?next=" + encodeURIComponent("/analytics?dateFrom=2026-01-01"));
  });

  it.each([
    ["not_authorized", /has not been added to Moneyball/],
    ["denied", /cancelled/],
    ["expired", /expired/],
    ["state", /could not be verified/],
    ["failed", /could not sign you in/],
    ["not_configured", /has not been set up/],
    ["something_else", /could not sign you in/],
  ])("explains a failed sign-in (%s)", async (code, text) => {
    vi.spyOn(api, "me").mockRejectedValue(new ApiError(401, "Sign in required"));
    window.history.replaceState(null, "", `/?login_error=${code}`);
    renderGate(`/?login_error=${code}`);
    expect(await screen.findByRole("alert")).toHaveTextContent(text);
    // the reason is shown once and then removed from the address bar
    await waitFor(() => expect(window.location.search).toBe(""));
  });

  it("shows the app with the account and user once signed in", async () => {
    stubData();
    vi.spyOn(api, "me").mockResolvedValue(participantMe);
    renderGate("/participants");
    expect(await screen.findByRole("heading", { name: "Participants" })).toBeInTheDocument();
    expect(screen.getByTitle("Your account")).toHaveTextContent("Alpha");
    expect(screen.getByTitle("riju@example.com")).toHaveTextContent("Riju");
    expect(screen.queryByRole("link", { name: "Accounts" })).toBeNull(); // not for participants
    expect(screen.queryByRole("combobox", { name: "Account" })).toBeNull();
  });

  it("explains when the server cannot be reached and lets the person retry", async () => {
    const me = vi.spyOn(api, "me").mockRejectedValueOnce(new ApiError(0, "Cannot reach the server. Check your connection and try again."));
    renderGate();
    expect(await screen.findByRole("alert")).toHaveTextContent("Cannot reach the server");
    me.mockResolvedValue(participantMe);
    stubData();
    await userEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(await screen.findByRole("navigation")).toBeInTheDocument();
  });

  it("returns to sign-in when the server says the session is gone", async () => {
    vi.spyOn(api, "me").mockResolvedValue(participantMe);
    // no api stubs for the page: its requests reach fetch, and the server answers 401
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response(
      JSON.stringify({ error: { code: "UNAUTHENTICATED", message: "Sign in required" } }),
      { status: 401, headers: { "Content-Type": "application/json" } })));
    renderGate("/participants");
    expect(await screen.findByRole("link", { name: /Continue with Google/ })).toBeInTheDocument();
    expect(screen.queryByRole("navigation")).toBeNull();
    vi.unstubAllGlobals();
  });

  it("signs out through the server and shows the sign-in page", async () => {
    stubData();
    vi.spyOn(api, "me").mockResolvedValue(participantMe);
    const logout = vi.spyOn(api, "logout").mockResolvedValue();
    renderGate("/participants");
    await userEvent.click(await screen.findByRole("button", { name: "Sign out" }));
    expect(logout).toHaveBeenCalled();
    expect(await screen.findByRole("link", { name: /Continue with Google/ })).toBeInTheDocument();
  });

  it("still shows the sign-in page if the sign-out request fails", async () => {
    stubData();
    vi.spyOn(api, "me").mockResolvedValue(participantMe);
    vi.spyOn(api, "logout").mockRejectedValue(new ApiError(0, "offline"));
    renderGate("/participants");
    await userEvent.click(await screen.findByRole("button", { name: "Sign out" }));
    expect(await screen.findByRole("link", { name: /Continue with Google/ })).toBeInTheDocument();
  });
});

describe("administrator without an account", () => {
  const noAccount = { ...adminMe, account: null };

  it("is taken to the accounts page and told to choose one", async () => {
    stubData();
    vi.spyOn(api, "me").mockResolvedValue(noAccount);
    vi.spyOn(api, "accounts").mockResolvedValue([{ id: 1, name: "Alpha", participantCount: 2 }]);
    renderGate("/");
    expect(await screen.findByRole("heading", { name: "Accounts" })).toBeInTheDocument();
    expect(screen.getByText("Choose an account to start working in it.")).toBeInTheDocument();
    expect(screen.queryByRole("heading", { name: "Expenses" })).toBeNull();
    // the switcher is there but nothing is selected
    expect(screen.getByRole("combobox", { name: "Account" })).toHaveValue("");
  });

  it("opens an account and lands on its expenses", async () => {
    stubData();
    const me = vi.spyOn(api, "me").mockResolvedValue(noAccount);
    vi.spyOn(api, "accounts").mockResolvedValue([{ id: 1, name: "Alpha", participantCount: 2 }, { id: 2, name: "Bravo", participantCount: 1 }]);
    const select = vi.spyOn(api, "selectAccount").mockImplementation(async () => {
      me.mockResolvedValue({ ...adminMe, account: { id: 2, name: "Bravo" } }); // what the server now reports
    });
    renderGate("/accounts");
    await userEvent.click((await screen.findAllByRole("button", { name: "Open" }))[1]);
    await waitFor(() => expect(select).toHaveBeenCalledWith(2));
    expect(await screen.findByRole("combobox", { name: "Account" })).toHaveValue("2");
    expect(screen.queryByText("Choose an account to start working in it.")).toBeNull();
  });

  it("switches account from the header and reloads the page data", async () => {
    stubData();
    const me = vi.spyOn(api, "me").mockResolvedValue(adminMe);
    vi.spyOn(api, "accounts").mockResolvedValue([{ id: 1, name: "Alpha", participantCount: 2 }, { id: 2, name: "Bravo", participantCount: 1 }]);
    const select = vi.spyOn(api, "selectAccount").mockImplementation(async () => {
      me.mockResolvedValue({ ...adminMe, account: { id: 2, name: "Bravo" } });
    });
    renderGate("/participants");
    const box = await screen.findByRole("combobox", { name: "Account" });
    expect(box).toHaveValue("1");
    const loads = (api.participants as ReturnType<typeof vi.fn>).mock.calls.length;
    await act(async () => { await userEvent.selectOptions(box, "2"); });
    expect(select).toHaveBeenCalledWith(2);
    await waitFor(() => expect((api.participants as ReturnType<typeof vi.fn>).mock.calls.length).toBeGreaterThan(loads));
  });
});
