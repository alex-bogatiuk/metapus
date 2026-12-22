package domain

import "slices"

// ListProjection narrows a list query to the exact columns required for an
// authorized HTTP list row and its policy inputs. Never constructed directly
// from raw HTTP strings — only from readaccess.Service.PlanList.
type ListProjection struct {
	BaseColumns      []string
	ExtensionColumns map[string][]string
}

// clone returns a deep defensive copy of p.
func (p ListProjection) clone() *ListProjection {
	cp := &ListProjection{
		BaseColumns: slices.Clone(p.BaseColumns),
	}
	if p.ExtensionColumns != nil {
		cp.ExtensionColumns = make(map[string][]string, len(p.ExtensionColumns))
		for table, cols := range p.ExtensionColumns {
			cp.ExtensionColumns[table] = slices.Clone(cols)
		}
	}
	return cp
}

// WithListProjection returns a copy of filter carrying a validated column
// projection for the list page read. Export, Count, Lookup, ListIDs and direct
// service callers never call this and continue reading full models.
func WithListProjection(filter ListFilter, proj ListProjection) ListFilter {
	filter.projection = proj.clone()
	return filter
}

// ProjectedList returns a defensive copy of the list projection attached to
// filter, if any.
func ProjectedList(filter ListFilter) (ListProjection, bool) {
	if filter.projection == nil {
		return ListProjection{}, false
	}
	return *filter.projection.clone(), true
}
