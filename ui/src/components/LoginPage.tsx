import { useEffect, useMemo } from "react";

const MESSAGES: Record<string, string> = {
  not_authorized: "This Google account has not been added to Moneyball. Ask your administrator to add your email address.",
  denied: "Google sign-in was cancelled.",
  state: "That sign-in attempt could not be verified. Please try again.",
  expired: "Your sign-in attempt expired. Please try again.",
  failed: "We could not sign you in with Google. Please try again.",
  not_configured: "Google sign-in has not been set up on this server yet.",
};

/** Reads why the last sign-in failed (the server redirects back with ?login_error=...). */
function readError(): string {
  const code = new URLSearchParams(window.location.search).get("login_error");
  if (!code) return "";
  return MESSAGES[code] ?? MESSAGES.failed;
}

/** Where to send the person after signing in: the page they were trying to open. */
function nextParam(): string {
  const p = new URLSearchParams(window.location.search);
  p.delete("login_error");
  const rest = p.toString();
  const target = window.location.pathname + (rest ? `?${rest}` : "");
  return target === "/" ? "" : `?next=${encodeURIComponent(target)}`;
}

export default function LoginPage() {
  const error = useMemo(readError, []);
  // the reason is shown once; keep it out of the address bar and out of bookmarks
  useEffect(() => {
    if (new URLSearchParams(window.location.search).has("login_error")) {
      const p = new URLSearchParams(window.location.search);
      p.delete("login_error");
      const rest = p.toString();
      window.history.replaceState(null, "", window.location.pathname + (rest ? `?${rest}` : ""));
    }
  }, []);

  return (
    <main className="login">
      <div className="card login-card">
        <div className="login-logo" aria-hidden="true">💰</div>
        <h1>Moneyball</h1>
        <p className="muted">Sign in to your expense tracker</p>
        {error && <div className="alert" role="alert">{error}</div>}
        <a className="btn google" href={`/api/v1/auth/google/login${nextParam()}`}>
          <svg viewBox="0 0 48 48" width="20" height="20" aria-hidden="true">
            <path fill="#EA4335" d="M24 9.5c3.5 0 6.6 1.2 9.1 3.6l6.8-6.8C35.8 2.4 30.3 0 24 0 14.6 0 6.5 5.4 2.6 13.2l7.9 6.1C12.4 13.6 17.7 9.5 24 9.5z" />
            <path fill="#4285F4" d="M46.5 24.5c0-1.6-.1-3.1-.4-4.5H24v9h12.7c-.6 3-2.3 5.5-4.8 7.2l7.5 5.8c4.4-4.1 7.1-10.1 7.1-17.5z" />
            <path fill="#FBBC05" d="M10.5 28.7a14.5 14.5 0 0 1 0-9.4l-7.9-6.1a24 24 0 0 0 0 21.6l7.9-6.1z" />
            <path fill="#34A853" d="M24 48c6.5 0 11.9-2.1 15.9-5.8l-7.5-5.8c-2.1 1.4-4.8 2.3-8.4 2.3-6.3 0-11.6-4.1-13.5-9.8l-7.9 6.1C6.5 42.6 14.6 48 24 48z" />
          </svg>
          Continue with Google
        </a>
        <p className="muted small">Only people your administrator has added can sign in.</p>
      </div>
    </main>
  );
}
