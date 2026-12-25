package attendance

import "erp/internal/platform/module"

type Module struct{}

func New() Module                { return Module{} }
func (Module) ID() string        { return "attendance" }
func (Module) Name() string      { return "Attendance" }
func (Module) Depends() []string { return []string{"people"} }
func (Module) Register(r *module.Registry) error {
	r.AddNav(module.NavItem{ID: "attendance", Label: "Attendance", Path: "/attendance", Order: 75})
	return nil
}
