package foundation

import "erp/internal/platform/module"

type Module struct{}

func New() Module                                { return Module{} }
func (Module) ID() string                        { return "foundation" }
func (Module) Name() string                      { return "Foundation" }
func (Module) Depends() []string                 { return nil }
func (Module) Register(r *module.Registry) error { return nil }
