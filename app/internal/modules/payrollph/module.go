package payrollph

import (
	"erp/internal/platform/module"
)

// Module is the PH payroll plugin/module. It owns PH statutory computation and
// payroll UI. Registration is build-time composition; runtime gating is handled
// by ERP_MODULES / config.ModuleEnabled.
type Module struct{}

func New() Module { return Module{} }

func (Module) ID() string        { return "payroll_ph" }
func (Module) Name() string      { return "Payroll (Philippines)" }
func (Module) Depends() []string { return []string{"people"} }

func (Module) Register(r *module.Registry) error {
	r.AddNav(module.NavItem{ID: "payroll", Label: "Payroll (PH)", Path: "/payroll", Order: 80})
	// Routes are mounted by web.Server today; this registry records module
	// metadata for composition and future route ownership extraction.
	return nil
}
