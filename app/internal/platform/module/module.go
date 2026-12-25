package module

import (
	"io/fs"
	"net/http"
)

// NavItem describes a sidebar entry contributed by a module.
type NavItem struct {
	ID    string // stable id, also used as "active" key
	Label string
	Path  string
	Order int
	Icon  string // inline SVG inner content is owned by template; keep key
}

// Module is a build-time plugin. Core composes modules into one binary.
type Module interface {
	ID() string
	Name() string
	Depends() []string
	Migrate() fs.FS // optional, may be nil
	Register(r *Registry) error
}

// Registry collects contributions from modules during composition.
type Registry struct {
	nav    []NavItem
	routes []func(*http.ServeMux)
}

func NewRegistry() *Registry { return &Registry{} }

func (r *Registry) AddNav(item NavItem) { r.nav = append(r.nav, item) }

func (r *Registry) AddRoutes(fn func(*http.ServeMux)) { r.routes = append(r.routes, fn) }

func (r *Registry) Nav() []NavItem { return append([]NavItem(nil), r.nav...) }

func (r *Registry) Mount(mux *http.ServeMux) {
	for _, fn := range r.routes {
		fn(mux)
	}
}
