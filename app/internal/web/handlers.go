package web

import (
	"net/http"
	"strconv"
	"strings"

	"erp/internal/domain"
)

func (s *Server) dashboard(w http.ResponseWriter, r *http.Request) {
	d, err := s.store.Dashboard(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	s.tmpl.render(w, "dashboard", viewData{
		Title: "Dashboard", Active: "dashboard", Backend: s.backend, Dashboard: d, EnabledModules: s.modules,
	})
}

func (s *Server) sales(w http.ResponseWriter, r *http.Request) {
	customers, err := s.store.ListCustomers(r.Context(), "")
	if err != nil {
		s.fail(w, err)
		return
	}
	orders, err := s.store.ListSalesOrders(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	s.tmpl.render(w, "sales", viewData{
		Title: "Sales", Active: "sales", Backend: s.backend,
		Customers: customers, Orders: orders, EnabledModules: s.modules,
	})
}

func (s *Server) customersTable(w http.ResponseWriter, r *http.Request) {
	customers, err := s.store.ListCustomers(r.Context(), r.URL.Query().Get("q"))
	if err != nil {
		s.fail(w, err)
		return
	}
	s.tmpl.partial(w, "customers_table", viewData{Customers: customers})
}

func (s *Server) createCustomer(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	c := domain.Customer{
		Code:  strings.TrimSpace(r.FormValue("code")),
		Name:  strings.TrimSpace(r.FormValue("name")),
		Email: strings.TrimSpace(r.FormValue("email")),
		City:  strings.TrimSpace(r.FormValue("city")),
	}
	_, err := s.store.CreateCustomer(r.Context(), c)
	customers, listErr := s.store.ListCustomers(r.Context(), r.FormValue("q"))
	if listErr != nil {
		s.fail(w, listErr)
		return
	}
	s.tmpl.partial(w, "customers_table", viewData{Customers: customers})
	if err != nil {
		s.toast(w, err.Error(), "danger")
		return
	}
	s.toast(w, "Customer added", "ok")
}

func (s *Server) inventory(w http.ResponseWriter, r *http.Request) {
	items, err := s.store.ListItems(r.Context(), "")
	if err != nil {
		s.fail(w, err)
		return
	}
	moves, err := s.store.ListStockMovements(r.Context(), 8)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.tmpl.render(w, "inventory", viewData{
		Title: "Inventory", Active: "inventory", Backend: s.backend,
		Items: items, Movements: moves, EnabledModules: s.modules,
	})
}

func (s *Server) itemsTable(w http.ResponseWriter, r *http.Request) {
	items, err := s.store.ListItems(r.Context(), r.URL.Query().Get("q"))
	if err != nil {
		s.fail(w, err)
		return
	}
	s.tmpl.partial(w, "items_table", viewData{Items: items})
}

func (s *Server) adjustStock(w http.ResponseWriter, r *http.Request) {
	itemID, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
	delta, _ := strconv.Atoi(r.FormValue("delta"))
	reason := strings.TrimSpace(r.FormValue("reason"))
	item, err := s.store.AdjustStock(r.Context(), itemID, delta, reason)

	items, listErr := s.store.ListItems(r.Context(), "")
	if listErr != nil {
		s.fail(w, listErr)
		return
	}
	s.tmpl.partial(w, "items_table", viewData{Items: items})
	if err != nil {
		s.toast(w, err.Error(), "danger")
		return
	}
	s.toast(w, "Stock updated for "+item.SKU, "ok")
}

func (s *Server) purchasing(w http.ResponseWriter, r *http.Request) {
	suppliers, err := s.store.ListSuppliers(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	s.tmpl.render(w, "purchasing", viewData{
		Title: "Purchasing", Active: "purchasing", Backend: s.backend, Suppliers: suppliers, EnabledModules: s.modules,
	})
}

func (s *Server) finance(w http.ResponseWriter, r *http.Request) {
	invoices, err := s.store.ListInvoices(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	d, err := s.store.Dashboard(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	s.tmpl.render(w, "finance", viewData{
		Title: "Finance", Active: "finance", Backend: s.backend,
		Invoices: invoices, Dashboard: d, EnabledModules: s.modules,
	})
}

func (s *Server) people(w http.ResponseWriter, r *http.Request) {
	employees, err := s.store.ListEmployees(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	s.tmpl.render(w, "people", viewData{
		Title: "People", Active: "people", Backend: s.backend, Employees: employees, EnabledModules: s.modules,
	})
}

func (s *Server) toast(w http.ResponseWriter, message, kind string) {
	s.tmpl.partial(w, "toast", toastMsg{Message: message, Kind: kind})
}

func (s *Server) fail(w http.ResponseWriter, err error) {
	s.log.Error("request failed", "err", err)
	http.Error(w, "internal error", http.StatusInternalServerError)
}
