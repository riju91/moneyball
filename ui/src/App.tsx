import { Link, NavLink, Route, Routes } from "react-router-dom";
import ExpenseList from "./pages/ExpenseList";
import ExpenseFormPage from "./pages/ExpenseFormPage";
import CategoriesPage from "./pages/CategoriesPage";
import ParticipantsPage from "./pages/ParticipantsPage";
import PaymentMethodsPage from "./pages/PaymentMethodsPage";
import { ToastProvider } from "./components/Toast";

export default function App() {
  return (
    <ToastProvider>
      <header className="app-header">
        <div className="container header-inner">
          <Link to="/" className="brand"><span className="logo">💰</span> Moneyball</Link>
          <nav>
            <NavLink to="/" end>Expenses</NavLink>
            <NavLink to="/categories">Categories</NavLink>
            <NavLink to="/payment-methods">Payment methods</NavLink>
            <NavLink to="/participants">Participants</NavLink>
            <NavLink to="/expenses/new" className="nav-cta">+ Add expense</NavLink>
          </nav>
        </div>
      </header>
      <main className="container">
        <Routes>
          <Route path="/" element={<ExpenseList />} />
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
