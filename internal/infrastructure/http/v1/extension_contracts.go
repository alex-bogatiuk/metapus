package v1

import (
	"reflect"
	"strings"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/contracts/spec"
)

type documentExtensionGroup struct {
	target entity.Definition
	header *extensionSpec
	parts  []*extensionSpec
}

// groupedExtensionContracts emits a route once for an add-on and document,
// regardless of how many of the document's parts the add-on extends.
func groupedExtensionContracts(extensions []ExtensionRegistration, baseRoutes []spec.RouteContract) spec.Bundle {
	var bundle spec.Bundle
	type groupKey struct{ owner, target string }
	groups := make(map[groupKey]*documentExtensionGroup)
	var order []*documentExtensionGroup
	for _, extension := range extensions {
		s := extension.extension()
		if s.target.Kind != entity.DocumentKind {
			catalog := extension.HTTPContracts()
			bundle.Contracts = append(bundle.Contracts, catalog.Contracts...)
			bundle.Routes = append(bundle.Routes, catalog.Routes...)
			continue
		}
		key := groupKey{s.owner, s.target.Key}
		group := groups[key]
		if group == nil {
			group = &documentExtensionGroup{target: s.target}
			groups[key] = group
			order = append(order, group)
		}
		if s.part == nil && s.added == nil {
			group.header = s
		} else {
			group.parts = append(group.parts, s)
		}
		name := s.contractName()
		request, response := s.line.create, s.line.read
		if s.added == nil {
			request, response = s.requestType(ownName), s.responseType(ownName)
		}
		bundle.Contracts = append(bundle.Contracts,
			spec.Contract{Name: name + "Request", Type: request, Direction: spec.Input},
			spec.Contract{Name: name + "Response", Type: response, Direction: spec.Output})
		if s.part == nil && s.added == nil {
			bundle.Contracts = append(bundle.Contracts,
				spec.Contract{Name: name + "ListRow", Type: s.listRowType(ownName), Direction: spec.Output})
		}
	}
	for _, group := range order {
		bundle.Routes = append(bundle.Routes, group.routes(baseRoutes)...)
	}
	return bundle
}

func (g *documentExtensionGroup) routes(baseRoutes []spec.RouteContract) []spec.RouteContract {
	base := "/document/" + g.target.Route
	read := g.target.Name + "Response"
	var result []spec.RouteContract
	seen := make(map[[3]string]bool)
	add := func(route spec.RouteContract) {
		if !strings.HasPrefix(route.Path, base+"/") && route.Path != base {
			return
		}
		if route.Response != read {
			return
		}
		key := [3]string{route.Scope, route.Method, route.Path}
		if seen[key] {
			return
		}
		seen[key] = true
		ext := spec.RouteContract{Scope: route.Scope, Method: route.Method, Path: route.Path, Extends: true}
		writesDocument := route.Request == "Create"+g.target.Name+"Request" || route.Request == "Update"+g.target.Name+"Request"
		if g.header != nil {
			name := g.header.contractName()
			ext.Response = name + "Response"
			if writesDocument {
				ext.Request = name + "Request"
			}
		}
		if len(g.parts) != 0 {
			ext.ResponsePartSchemas = make(map[string]string, len(g.parts))
			if writesDocument {
				ext.RequestPartSchemas = make(map[string]string, len(g.parts))
			}
			for _, part := range g.parts {
				name := part.contractName()
				var field string
				if part.added != nil {
					field = part.added.Field
					ext.ResponseParts = append(ext.ResponseParts, field)
					if writesDocument {
						ext.AddedRequestFields = append(ext.AddedRequestFields, field)
					}
				} else {
					field = part.part.Field
				}
				ext.ResponsePartSchemas[field] = name + "Response"
				if writesDocument {
					ext.RequestPartSchemas[field] = name + "Request"
				}
			}
		}
		result = append(result, ext)
	}
	// The standard declarative routes are available even for an extension
	// declared on its own. Basis routes come from the actual registrations.
	if g.header != nil {
		result = append(result, spec.RouteContract{
			Scope:        "api",
			Method:       "GET",
			Path:         base,
			ResponseItem: g.header.contractName() + "ListRow",
			Extends:      true,
		})
	}
	placeholder := reflect.TypeFor[struct{}]()
	for _, route := range spec.EntityOf(g.target, autoDocumentCapabilities, placeholder, placeholder, placeholder, placeholder, "").Routes {
		add(route)
	}
	for _, route := range baseRoutes {
		add(route)
	}
	return result
}
