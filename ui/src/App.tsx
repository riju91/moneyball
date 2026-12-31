import { useEffect, useState } from "react";
import { Link, NavLink, Route, Routes, useLocation } from "react-router-dom";
import AnalyticsPage from "./pages/AnalyticsPage";
import ExpenseList from "./pages/ExpenseList";
import ExpenseFormPage from "./pages/ExpenseFormPage";
import CategoriesPage from "./pages/CategoriesPage";
import ParticipantsPage from "./pages/ParticipantsPage";
import PaymentMethodsPage from "./pages/PaymentMethodsPage";
import { ToastProvider } from "./components/Toast";
import { clearCredentials } from "./auth";
import { IS_NATIVE_APP } from "./config";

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
  // on phones "+ Add expense" floats bottom-right; it would cover the form buttons, so hide it there
  const onFormPage = useLocation().pathname.startsWith("/expenses/");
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
            {IS_NATIVE_APP && <button type="button" className="nav-signout" onClick={clearCredentials}>Sign out</button>}
            <NavLink to="/expenses/new" className="nav-cta">+ Add expense</NavLink>
          </nav>
        </div>
      </header>
      <main className="container">
        <Routes>
          <Route path="/" element={<ExpenseList />} />
          <Route path="/analytics" element={<AnalyticsPage />} />
          <Route path="/expenses/new" element={<ExpenseFormPage />} />
          <Route path="/expenses/:id/edit" element={<ExpenseFormPage />} />
          <Route path="/categories" element={<CategoriesPage />} />
          <Route path="/payment-methods" element={<PaymentMethodsPage />} />
          <Route path="/participants" element={<ParticipantsPage />} />
          <Route path="*" element={<p className="empty">Page not found. <Link to="/">Back to expenses</Link></p>} />
        </Routes>
      </main>
    </ToastProvider>
  );
}
