import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import { api, ApiError } from "../api";
import { authHeader, basicHeader, clearCredentials, setCredentials } from "../auth";
import LoginGate from "./LoginGate";

afterEach(() => { clearCredentials(); vi.restoreAllMocks(); });
const app = () => render(<LoginGate><p>secret app</p></LoginGate>);
async function fill(user: string, pass: string) {
  await userEvent.type(screen.getByLabelText("Username"), user);
  await userEvent.type(screen.getByLabelText("Password"), pass);
  await userEvent.click(screen.getByRole("button", { name: "Sign in" }));
}

describe("LoginGate", () => {
  it("hides the app until signed in", () => {
    app();
    expect(screen.queryByText("secret app")).toBeNull();
    expect(screen.getByRole("form", { name: "Sign in" })).toBeInTheDocument();
  });

  it("shows the app straight away when already signed in", () => {
    setCredentials("a", "b");
    app();
    expect(screen.getByText("secret app")).toBeInTheDocument();
  });

  it("verifies against the server, then stores the credentials in memory", async () => {
    const check = vi.spyOn(api, "checkCredentials").mockResolvedValue([]);
    app();
    await fill("riju", "pw");
    expect(check).toHaveBeenCalledWith(basicHeader("riju", "pw"));
    expect(await screen.findByText("secret app")).toBeInTheDocument();
    expect(authHeader()).toBe(basicHeader("riju", "pw"));
  });

  it("rejects wrong credentials without storing them", async () => {
    vi.spyOn(api, "checkCredentials").mockRejectedValue(new ApiError(401, "authentication required"));
    app();
    await fill("riju", "bad");
    expect(await screen.findByRole("alert")).toHaveTextContent("Wrong username or password");
    expect(authHeader()).toBeNull();
    expect(screen.queryByText("secret app")).toBeNull();
  });

  it("explains network failures instead of calling them a bad password", async () => {
    vi.spyOn(api, "checkCredentials").mockRejectedValue(new ApiError(0, "Cannot reach the server. Check your connection and try again."));
    app();
    await fill("riju", "pw");
    expect(await screen.findByRole("alert")).toHaveTextContent("Cannot reach the server");
  });

  it("requires both fields", async () => {
    const check = vi.spyOn(api, "checkCredentials");
    app();
    await userEvent.click(screen.getByRole("button", { name: "Sign in" }));
    expect(screen.getByRole("alert")).toHaveTextContent("Enter your username and password");
    expect(check).not.toHaveBeenCalled();
  });

  it("returns to the sign-in screen when the session is cleared (sign out / 401)", async () => {
    setCredentials("a", "b");
    app();
    expect(screen.getByText("secret app")).toBeInTheDocument();
    clearCredentials();
    await waitFor(() => expect(screen.queryByText("secret app")).toBeNull());
    expect(screen.getByRole("form", { name: "Sign in" })).toBeInTheDocument();
  });

  it("tells the user the server may be waking up when sign-in is slow", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    vi.spyOn(api, "checkCredentials").mockReturnValue(new Promise(() => {})); // never resolves
    app();
    await fill("riju", "pw");
    expect(screen.queryByRole("status")).toBeNull();
    vi.advanceTimersByTime(4100);
    expect(await screen.findByRole("status")).toHaveTextContent("Waking up the server");
    vi.useRealTimers();
  });
});
