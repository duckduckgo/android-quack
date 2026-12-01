package domain

import (
	"fmt"
	"slices"
)

// Catalog holds immutable definitions in declaration order. Catalog{} is empty.
type Catalog struct {
	capabilities []Capability
}

// All returns a copy of every definition in declaration order.
func (c Catalog) All() []Capability {
	return slices.Clone(c.capabilities)
}

// Lookup selects an exact, case-sensitive name. An empty kind is unqualified;
// otherwise kind must be ActionKind or RecipeKind. Invalid requests, missing
// names, and unqualified collisions return a CatalogError and Capability{}.
// Candidate identities in ambiguity errors preserve declaration order. Names
// are literal; Lookup does not parse prefixes or other qualifier syntax.
func (c Catalog) Lookup(name string, kind CapabilityKind) (Capability, error) {
	problem := &CatalogError{
		Name: name,
		Kind: kind,
	}
	if !validCapabilityName(kind, name) {
		problem.Code, problem.Field = InvalidCatalogLookup, "name"
		return Capability{}, problem
	}
	if kind != "" && !validCapabilityKind(kind) {
		problem.Code, problem.Field = InvalidCatalogLookup, "kind"
		return Capability{}, problem
	}
	var found Capability
	for _, capability := range c.capabilities {
		id := capability.ID()
		if id.Name() == name && (kind == "" || id.Kind() == kind) {
			found = capability
			problem.Candidates = append(problem.Candidates, id)
		}
	}
	switch len(problem.Candidates) {
	case 0:
		problem.Code = MissingCatalogCapability
		return Capability{}, problem
	case 1:
		return found, nil
	default:
		problem.Code = AmbiguousCatalogCapability
		return Capability{}, problem
	}
}

// NewCatalog copies definitions created by NewCapability. An invalid entry or
// repeated ID returns a CatalogError. An empty capability list is valid.
// Duplicate errors retain both source labels in declaration order. An action
// and a recipe may share a name. Failure returns an empty
// catalog, never a partial catalog. Callers must not mutate the input slice
// concurrently with construction.
func NewCatalog(capabilities []Capability) (Catalog, error) {
	seen := make(map[CapabilityID]string, len(capabilities))
	for _, capability := range capabilities {
		if !capability.valid {
			return Catalog{}, &CatalogError{
				Code:  InvalidCatalogCapability,
				Field: "capabilities",
			}
		}
		id := capability.ID()
		if source, exists := seen[id]; exists {
			return Catalog{}, &CatalogError{
				Code: DuplicateCatalogCapability,
				ID:   id,
				Sources: []string{
					source,
					capability.Source(),
				},
			}
		}
		seen[id] = capability.Source()
	}
	return Catalog{
		capabilities: slices.Clone(capabilities),
	}, nil
}

// CatalogErrorCode identifies a construction or lookup failure.
type CatalogErrorCode string

const (
	// InvalidCatalogCapability reports a Capability{} entry supplied to NewCatalog.
	InvalidCatalogCapability CatalogErrorCode = "invalid_catalog_capability"
	// DuplicateCatalogCapability reports definitions with the same identity.
	DuplicateCatalogCapability CatalogErrorCode = "duplicate_catalog_capability"
	// InvalidCatalogLookup reports an invalid lookup name or kind.
	InvalidCatalogLookup CatalogErrorCode = "invalid_catalog_lookup"
	// MissingCatalogCapability reports no definition matching the request.
	MissingCatalogCapability CatalogErrorCode = "missing_catalog_capability"
	// AmbiguousCatalogCapability reports an unqualified name with both kinds.
	AmbiguousCatalogCapability CatalogErrorCode = "ambiguous_catalog_capability"
)

// CatalogError exposes construction and lookup problems for adapter presentation.
// Name and Kind preserve a lookup request, including an empty unqualified kind.
// Field identifies invalid input. ID and Sources identify duplicate definitions;
// Sources holds both labels in declaration order, even when the labels are equal.
// Candidates holds matching identities in declaration order for ambiguity.
// Error slices belong to the caller and never share catalog storage.
type CatalogError struct {
	Code       CatalogErrorCode
	Name       string
	Kind       CapabilityKind
	Field      string
	ID         CapabilityID
	Sources    []string
	Candidates []CapabilityID
}

// Error describes a catalog failure with the relevant request or provenance.
func (e *CatalogError) Error() string {
	if e.Code == DuplicateCatalogCapability {
		return fmt.Sprintf("%s: capability %s %q: sources %q", e.Code, e.ID.Kind(), e.ID.Name(), e.Sources)
	}
	return fmt.Sprintf("%s: capability %s %q: %s", e.Code, e.Kind, e.Name, e.Field)
}
