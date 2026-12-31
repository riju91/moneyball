/** Build-time settings. The web build leaves both unset and talks to its own origin. */

/** Absolute address of the API for the mobile apps, e.g. https://moneyball.onrender.com (no trailing slash). */
export const API_ORIGIN: string = ((import.meta.env.VITE_API_BASE_URL as string | undefined) ?? "").replace(/\/+$/, "");

/** True in the Android/iOS shells (built with `vite build --mode mobile`): sign-in screen, cross-origin API. */
export const IS_NATIVE_APP: boolean = import.meta.env.MODE === "mobile";

/** Free Render instances sleep when idle; the first request can take a minute. */
export const REQUEST_TIMEOUT_MS = 70_000;
