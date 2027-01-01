import { useEffect, useState } from "react";
import { Link, Navigate, NavLink, Route, Routes, useLocation } from "react-router-dom";
import AccountsPage from "./pages/AccountsPage";
import AnalyticsPage from "./pages/AnalyticsPage";
import ExpenseList from "./pages/ExpenseList";
import ExpenseFormPage from "./pages/ExpenseFormPage";
import CategoriesPage from "./pages/CategoriesPage";
import ParticipantsPage from "./pages/ParticipantsPage";
import PaymentMethodsPage from "./pages/PaymentMethodsPage";
import { ToastProvider } from "./components/Toast";
import AccountSwitcher from "./components/AccountSwitcher";
import { useSession } from "./session";

/**
 * Filters follow you between Expenses and Analytics: while on either page the query string
 * (minus pagination) is remembered, and both nav links carry it to the other page.
 */
function useCarriedFilters() {
  const { pathname, search } = useLocation();
  const [carried, setCarried] = useState("");
  useEffect(() => {
    if (pathname !== "/" && pathname !== "/analytics") return;
    const p = new URLSearchParams(search);
    p.delete("page");
    setCarried(p.toString() ? `?${p.toString()}` : "");
  }, [pathname, search]);
  return carried;
}

export default function App() {
  const carried = useCarriedFilters();
  const { me, signOut } = useSession();
  // an administrator who has not chosen an account has no data to show yet
  const needsAccount = me.isAdmin && !me.account;
  // on phones "+ Add expense" floats bottom-right; it would cover the form buttons, so hide it there
  const { pathname } = useLocation();
  const onFormPage = pathname.startsWith("/expenses/");
  return (
    <ToastProvider>
      <header className={"app-header" + (onFormPage ? " no-fab" : "")}>
        <div className="container header-inner">
          <Link to="/" className="brand"><span className="logo">💰</span> Moneyball</Link>
          <nav>
            <NavLink to={{ pathname: "/", search: carried }} end>Expenses</NavLink>
            <NavLink to={{ pathname: "/analytics", search: carried }}>Analytics</NavLink>
            <NavLink to="/categories">Categories</NavLink>
            <NavLink to="/payment-methods">Payment methods</NavLink>
            <NavLink to="/participants">Participants</NavLink>
            {me.isAdmin && <NavLink to="/accounts">Accounts</NavLink>}
            <span className="who">
              <AccountSwitcher />
              <span className="who-name" title={me.email}>{me.name || me.email}</span>
              <button type="button" className="nav-signout" onClick={() => void signOut()}>Sign out</button>
            </span>
            <NavLink to="/expenses/new" className="nav-cta">+ Add expense</NavLink>
          </nav>
        </div>
      </header>
      {/* keyed by account, so switching accounts reloads every page */}
      <main className="container" key={me.account?.id ?? 0}>
        {needsAccount && pathname !== "/accounts" ? <Navigate to="/accounts" replace /> : (
        <Routes>
          <Route path="/accounts" element={<AccountsPage />} />
          <Route path="/" element={<ExpenseList />} />
          <Route path="/analytics" element={<AnalyticsPage />} />
          <Route path="/expenses/new" element={<ExpenseFormPage />} />
          <Route path="/expenses/:id/edit" element={<ExpenseFormPage />} />
          <Route path="/categories" element={<CategoriesPage />} />
          <Route path="/payment-methods" element={<PaymentMethodsPage />} />
          <Route path="/participants" element={<ParticipantsPage />} />
          <Route path="*" element={<p className="empty">Page not found. <Link to="/">Back to expenses</Link></p>} />
        </Routes>
        )}
      </main>
    </ToastProvider>
  );
}
