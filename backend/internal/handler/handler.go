package handler

import (
	"context"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"moneyball/backend/internal/auth"
	"moneyball/backend/internal/domain"
)

// Deps are the collaborators the HTTP layer needs.
type Deps struct {
	Expenses       domain.ExpenseService
	Categories     domain.CategoryService
	CategoryRules  domain.CategoryRuleService
	Recurring      domain.RecurringService
	Participants   domain.ParticipantService
	PaymentMethods domain.PaymentMethodService
	Accounts       domain.AccountService
	Drafts         domain.DraftService
	APIKeys        domain.APIKeyService
	// Auth resolves sessions; Identity is Google (nil = sign-in is not configured).
	Auth     Authenticator
	Identity auth.IdentityProvider
	// CookieSecure marks cookies Secure (HTTPS only) and enables HSTS.
	CookieSecure   bool
	Pinger         domain.Pinger
	Logger         *slog.Logger
	AllowedOrigins []string
	// StaticDir serves a built UI (with SPA fallback) for every non-API route when set.
	StaticDir string
	// Limits are the per-client rate limits; the zero value turns them all off.
	Limits Limits
}

type Handler struct{ Deps }

// NewRouter builds the HTTP router.
func NewRouter(d Deps) http.Handler {
	if d.Logger == nil {
		d.Logger = slog.Default()
	}
	h := &Handler{d}
	r := chi.NewRouter()
	// note: no middleware.RealIP, it trusts X-Forwarded-For from anyone; see clientKey
	r.Use(middleware.RequestID, middleware.Recoverer)
	r.Use(h.requestLog, h.securityHeaders, cors(d.AllowedOrigins))

	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 200, map[string]string{"status": "ok"}) })
	r.Get("/readyz", h.ready)

	apiLimit := h.limit(newLimiterIf(d.Limits.APIPerMinute))
	authLimit := h.limit(newLimiterIf(d.Limits.AuthPerMinute))
	exportLimit := h.limit(newLimiterIf(d.Limits.ExportPerMinute))

	r.Route("/api/v1", func(r chi.Router) {
		r.Use(apiLimit)

		// Other apps create drafts here with an API key (Authorization: Bearer). A key works
		// on these three routes only, and a browser session works on neither.
		r.Route("/integrations", func(r chi.Router) {
			r.Use(h.requireAPIKey)
			r.Post("/drafts", h.createDraftFromKey)
			r.Get("/drafts/{id}", h.getDraftFromKey)
			r.Get("/reference", h.getReferenceFromKey)
		})

		// everything below is for the browser: cookie session plus the CSRF header
		r.Group(func(r chi.Router) {
			r.Use(csrf)

			// sign-in: open to everyone. The two calls that involve Google are limited harder.
			r.With(authLimit).Get("/auth/google/login", h.googleLogin)
			r.With(authLimit).Get("/auth/google/callback", h.googleCallback)
			r.Get("/auth/me", h.me)
			r.Post("/auth/logout", h.logout)

			// everything below needs a signed-in user
			r.Group(func(r chi.Router) {
				r.Use(h.requireUser)
				r.Post("/auth/account", h.selectAccount) // admins pick the account to work in

				// administrators manage the accounts themselves
				r.Route("/accounts", func(r chi.Router) {
					r.Use(requireAdmin)
					r.Get("/", h.listAccounts)
					r.Post("/", h.createAccount)
					r.Put("/{id}", h.updateAccount)
					r.Delete("/{id}", h.deleteAccount)
				})

				// all data lives in an account: these routes only run with one selected
				r.Group(func(r chi.Router) {
					r.Use(requireAccount)
					r.Route("/expenses", func(r chi.Router) {
						r.Get("/", h.listExpenses)
						r.With(exportLimit).Get("/export", h.exportExpenses)
						r.Post("/", h.createExpense)
						r.Get("/{id}", h.getExpense)
						r.Put("/{id}", h.updateExpense)
						r.Delete("/{id}", h.deleteExpense)
					})
					r.Route("/recurring-expenses", func(r chi.Router) {
						r.Post("/", h.createRecurring)
						r.Get("/{id}", h.getRecurring)
						r.Put("/{id}", h.updateRecurring)
						r.Delete("/{id}", h.deleteRecurring)
					})
					r.Get("/summary", h.summary)
					r.Get("/analytics", h.analytics)
					r.Get("/analytics/series", h.analyticsSeries)
					r.Get("/payment-method-types", func(w http.ResponseWriter, _ *http.Request) {
						writeJSON(w, 200, domain.PaymentMethodTypes)
					})
					r.Get("/payment-methods", h.listPaymentMethods)
					r.Post("/payment-methods", h.createPaymentMethod)
					r.Get("/payment-methods/{id}", h.getPaymentMethod)
					r.Put("/payment-methods/{id}", h.updatePaymentMethod)
					r.Delete("/payment-methods/{id}", h.deletePaymentMethod)
					// everyone in the account can see its participants; only an admin changes them
					r.Get("/participants", h.listParticipants)
					r.Get("/participants/{id}", h.getParticipant)
					r.With(requireAdmin).Post("/participants", h.createParticipant)
					r.With(requireAdmin).Put("/participants/{id}", h.updateParticipant)
					r.With(requireAdmin).Delete("/participants/{id}", h.deleteParticipant)
					r.Get("/categories", h.listCategories)
					r.Post("/categories", h.createCategory)
					r.Get("/categories/{id}", h.getCategory)
					r.Put("/categories/{id}", h.updateCategory)
					r.Delete("/categories/{id}", h.deleteCategory)
					// rules are edited by anyone in the account, like the categories they point at
					r.Get("/category-rules", h.listCategoryRules)
					r.Post("/category-rules", h.createCategoryRule)
					r.Post("/category-rules/reorder", h.reorderCategoryRules)
					r.Get("/category-rules/{id}", h.getCategoryRule)
					r.Put("/category-rules/{id}", h.updateCategoryRule)
					r.Delete("/category-rules/{id}", h.deleteCategoryRule)
					r.Post("/categories/{id}/subcategories", h.createSubcategory)
					r.Put("/subcategories/{id}", h.updateSubcategory)
					r.Delete("/subcategories/{id}", h.deleteSubcategory)
					r.Route("/drafts", func(r chi.Router) {
						r.Get("/", h.listDrafts)
						r.Get("/{id}", h.getDraft)
						r.Put("/{id}", h.updateDraft)
						r.Delete("/{id}", h.discardDraft)
						r.Post("/{id}/approve", h.approveDraft)
					})
					// keys are handed out by administrators, for the account they are working in
					r.Route("/api-keys", func(r chi.Router) {
						r.Use(requireAdmin)
						r.Get("/", h.listAPIKeys)
						r.Post("/", h.createAPIKey)
						r.Delete("/{id}", h.revokeAPIKey)
					})
				})
			})
		})
	})
	if d.StaticDir != "" {
		r.NotFound(spaHandler(d.StaticDir))
	}
	return r
}

func (h *Handler) ready(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if h.Pinger != nil {
		if err := h.Pinger.Ping(ctx); err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "db unavailable"})
			return
		}
	}
	writeJSON(w, 200, map[string]string{"status": "ready"})
}

func idParam(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		badRequest(w, "invalid id")
		return 0, false
	}
	return id, true
}

// ---- expenses ----

func (h *Handler) createExpense(w http.ResponseWriter, r *http.Request) {
	var req expenseRequest
	if !decode(w, r, &req) {
		return
	}
	in, ve := req.toInput()
	if ve.HasErrors() {
		writeError(w, h.Logger, ve)
		return
	}
	e, err := h.Expenses.Create(r.Context(), in)
	if err != nil {
		writeError(w, h.Logger, err)
		return
	}
	writeJSON(w, http.StatusCreated, toExpenseResponse(e))
}

func (h *Handler) getExpense(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	e, err := h.Expenses.Get(r.Context(), id)
	if err != nil {
		writeError(w, h.Logger, err)
		return
	}
	writeJSON(w, 200, toExpenseResponse(e))
}

func (h *Handler) updateExpense(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	var req expenseRequest
	if !decode(w, r, &req) {
		return
	}
	in, ve := req.toInput()
	if ve.HasErrors() {
		writeError(w, h.Logger, ve)
		return
	}
	e, err := h.Expenses.Update(r.Context(), id, in)
	if err != nil {
		writeError(w, h.Logger, err)
		return
	}
	writeJSON(w, 200, toExpenseResponse(e))
}

func (h *Handler) deleteExpense(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	if err := h.Expenses.Delete(r.Context(), id); err != nil {
		writeError(w, h.Logger, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func parseFilter(r *http.Request) (domain.ExpenseFilter, *domain.ValidationError) {
	q := r.URL.Query()
	ve := domain.NewValidationError()
	f := domain.ExpenseFilter{Sort: q.Get("sort")}

	intParam := func(name string, dst *int, min int) {
		if v := q.Get(name); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < min {
				ve.Add(name, "must be an integer >= "+strconv.Itoa(min))
				return
			}
			*dst = n
		}
	}
	idParam := func(name string) *int64 {
		v := q.Get(name)
		if v == "" {
			return nil
		}
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n <= 0 {
			ve.Add(name, "must be a positive integer")
			return nil
		}
		return &n
	}
	dateParam := func(name string) *time.Time {
		v := q.Get(name)
		if v == "" {
			return nil
		}
		d, err := time.Parse(dateLayout, v)
		if err != nil {
			ve.Add(name, "must be in YYYY-MM-DD format")
			return nil
		}
		return &d
	}
	intParam("page", &f.Page, 1)
	intParam("pageSize", &f.PageSize, 1)
	f.CategoryType = strings.ToUpper(q.Get("categoryType"))
	f.CategoryID = idParam("categoryId")
	f.SubcategoryID = idParam("subcategoryId")
	f.DateFrom = dateParam("dateFrom")
	f.DateTo = dateParam("dateTo")
	if v := q.Get("paymentMethodId"); strings.EqualFold(v, "none") {
		f.NoPaymentMethod = true
	} else {
		f.PaymentMethodID = idParam("paymentMethodId")
	}
	f.PaidByID = idParam("paidById")
	return f, ve
}

func (h *Handler) listExpenses(w http.ResponseWriter, r *http.Request) {
	f, ve := parseFilter(r)
	if ve.HasErrors() {
		writeError(w, h.Logger, ve)
		return
	}
	page, err := h.Expenses.List(r.Context(), f)
	if err != nil {
		writeError(w, h.Logger, err)
		return
	}
	// the service normalises page/pageSize defaults; recompute for the response
	pageNo, size := f.Page, f.PageSize
	if pageNo < 1 {
		pageNo = 1
	}
	if size < 1 {
		size = 20
	}
	if size > 100 {
		size = 100
	}
	resp := expenseListResponse{
		Items: make([]expenseResponse, 0, len(page.Items)), Page: pageNo, PageSize: size,
		TotalItems: page.Total, TotalPages: int(math.Ceil(float64(page.Total) / float64(size))),
		TotalAmount: Rupees(page.TotalAmountPaise),
	}
	for i := range page.Items {
		resp.Items = append(resp.Items, toExpenseResponse(&page.Items[i]))
	}
	writeJSON(w, 200, resp)
}

// ---- categories ----

func (h *Handler) listCategories(w http.ResponseWriter, r *http.Request) {
	cats, err := h.Categories.List(r.Context())
	if err != nil {
		writeError(w, h.Logger, err)
		return
	}
	writeJSON(w, 200, cats)
}

func (h *Handler) createCategory(w http.ResponseWriter, r *http.Request) {
	var req categoryRequest
	if !decode(w, r, &req) {
		return
	}
	c, err := h.Categories.CreateCategory(r.Context(), req.Name, req.Color, req.Type)
	if err != nil {
		writeError(w, h.Logger, err)
		return
	}
	writeJSON(w, http.StatusCreated, c)
}

func (h *Handler) updateCategory(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	var req categoryRequest
	if !decode(w, r, &req) {
		return
	}
	c, err := h.Categories.UpdateCategory(r.Context(), id, req.Name, req.Color, req.Type)
	if err != nil {
		writeError(w, h.Logger, err)
		return
	}
	writeJSON(w, 200, c)
}

func (h *Handler) deleteCategory(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	if err := h.Categories.DeleteCategory(r.Context(), id); err != nil {
		writeError(w, h.Logger, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) createSubcategory(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	var req subcategoryRequest
	if !decode(w, r, &req) {
		return
	}
	s, err := h.Categories.CreateSubcategory(r.Context(), id, req.Name)
	if err != nil {
		writeError(w, h.Logger, err)
		return
	}
	writeJSON(w, http.StatusCreated, s)
}

func (h *Handler) updateSubcategory(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	var req subcategoryRequest
	if !decode(w, r, &req) {
		return
	}
	s, err := h.Categories.UpdateSubcategory(r.Context(), id, req.Name)
	if err != nil {
		writeError(w, h.Logger, err)
		return
	}
	writeJSON(w, 200, s)
}

func (h *Handler) deleteSubcategory(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	if err := h.Categories.DeleteSubcategory(r.Context(), id); err != nil {
		writeError(w, h.Logger, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- recurring expenses ----

func (h *Handler) createRecurring(w http.ResponseWriter, r *http.Request) {
	var req recurringRequest
	if !decode(w, r, &req) {
		return
	}
	in, ve := req.toInput()
	if ve.HasErrors() {
		writeError(w, h.Logger, ve)
		return
	}
	rec, err := h.Recurring.Create(r.Context(), in)
	if err != nil {
		writeError(w, h.Logger, err)
		return
	}
	writeJSON(w, http.StatusCreated, toRecurringResponse(rec))
}

func (h *Handler) getRecurring(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	rec, err := h.Recurring.Get(r.Context(), id)
	if err != nil {
		writeError(w, h.Logger, err)
		return
	}
	writeJSON(w, 200, toRecurringResponse(rec))
}

func (h *Handler) updateRecurring(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	var req recurringUpdateRequest
	if !decode(w, r, &req) {
		return
	}
	u, ve := req.toUpdate()
	if ve.HasErrors() {
		writeError(w, h.Logger, ve)
		return
	}
	rec, err := h.Recurring.Update(r.Context(), id, u)
	if err != nil {
		writeError(w, h.Logger, err)
		return
	}
	writeJSON(w, 200, toRecurringResponse(rec))
}

func (h *Handler) deleteRecurring(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	if err := h.Recurring.Delete(r.Context(), id); err != nil {
		writeError(w, h.Logger, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) getCategory(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	c, err := h.Categories.Get(r.Context(), id)
	if err != nil {
		writeError(w, h.Logger, err)
		return
	}
	writeJSON(w, 200, c)
}

func (h *Handler) analyticsSeries(w http.ResponseWriter, r *http.Request) {
	f, ve := parseFilter(r)
	if ve.HasErrors() {
		writeError(w, h.Logger, ve)
		return
	}
	s, err := h.Expenses.SpendSeries(r.Context(), f, domain.Granularity(r.URL.Query().Get("granularity")))
	if err != nil {
		writeError(w, h.Logger, err)
		return
	}
	writeJSON(w, 200, toSpendSeries(s))
}

func (h *Handler) analytics(w http.ResponseWriter, r *http.Request) {
	f, ve := parseFilter(r)
	if ve.HasErrors() {
		writeError(w, h.Logger, ve)
		return
	}
	a, err := h.Expenses.Analytics(r.Context(), f)
	if err != nil {
		writeError(w, h.Logger, err)
		return
	}
	writeJSON(w, 200, toAnalytics(a))
}

func (h *Handler) summary(w http.ResponseWriter, r *http.Request) {
	f, ve := parseFilter(r)
	today := time.Now().UTC()
	if v := r.URL.Query().Get("today"); v != "" {
		d, err := time.Parse(dateLayout, v)
		if err != nil {
			ve.Add("today", "must be in YYYY-MM-DD format")
		} else {
			today = d
		}
	}
	if ve.HasErrors() {
		writeError(w, h.Logger, ve)
		return
	}
	s, err := h.Expenses.Summary(r.Context(), f, today)
	if err != nil {
		writeError(w, h.Logger, err)
		return
	}
	writeJSON(w, 200, summaryResponse{toTotals(s.YTD), toTotals(s.Month), toTotals(s.Filtered)})
}
