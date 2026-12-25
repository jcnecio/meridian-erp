package people

import "erp/internal/platform/module"

type Module struct{}

func New() Module                { return Module{} }
func (Module) ID() string        { return "people" }
func (Module) Name() string      { return "People" }
func (Module) Depends() []string { return []string{"foundation"} }
func (Module) Register(r *module.Registry) error {
	r.AddNav(module.NavItem{ID: "people", Label: "People", Path: "/people", Order: 70})
	return nil
}
