package sort

import (
	"strings"

	"github.com/darksworm/argonaut/pkg/model"
)

// Semantic ordering for sync statuses (problems first when ascending)
var syncStatusOrder = map[string]int{
	"OutOfSync": 0,
	"Unknown":   1,
	"Synced":    2,
}

// Semantic ordering for health statuses (problems first when ascending)
var healthStatusOrder = map[string]int{
	"Degraded":    0,
	"Missing":     1,
	"Progressing": 2,
	"Suspended":   3,
	"Unknown":     4,
	"Healthy":     5,
}

// Sortable is satisfied by types that expose a SortKey for semantic ordering.
type Sortable interface {
	SortKey() model.SortKey
}

// comparatorGeneric provides a less function for any type implementing Sortable.
// For health/sync fields: primary ordering is semantic, first tiebreak is name,
// final tiebreak (when names are equal) is kind then name.
// For name field: primary ordering is name, tiebreak is kind.
func comparatorGeneric[T Sortable](config model.SortConfig) func(a, b T) bool {
	return func(a, b T) bool {
		ak := a.SortKey()
		bk := b.SortKey()
		cmp := comparePrimary(config.Field, ak, bk)

		// If primary field is equal and not name, fall back to name for stability
		if cmp == 0 && config.Field != model.SortFieldName {
			cmp = compareNames(ak, bk)
		}

		if cmp != 0 {
			return orderedBy(cmp, config.Direction)
		}

		// Tiebreak by (kind, name) case-insensitive
		cmp = strings.Compare(strings.ToLower(ak.Kind), strings.ToLower(bk.Kind))
		if cmp == 0 {
			cmp = compareNames(ak, bk)
		}

		return orderedBy(cmp, config.Direction)
	}
}

// comparePrimary compares two keys by the configured sort field; any field
// other than health or sync compares names.
func comparePrimary(field model.SortField, ak, bk model.SortKey) int {
	switch field {
	case model.SortFieldHealth:
		return compareHealthStatus(ak.Health, bk.Health)
	case model.SortFieldSync:
		return compareSyncStatus(ak.Sync, bk.Sync)
	default:
		return compareNames(ak, bk)
	}
}

func compareNames(ak, bk model.SortKey) int {
	return strings.Compare(strings.ToLower(ak.Name), strings.ToLower(bk.Name))
}

// orderedBy reports whether a comparison result puts a before b; any direction
// other than descending sorts ascending.
func orderedBy(cmp int, direction model.SortDirection) bool {
	if direction == model.SortDesc {
		return cmp > 0
	}
	return cmp < 0
}

// compareSyncStatus compares sync statuses using semantic ordering
func compareSyncStatus(a, b string) int {
	orderA := getStatusOrder(syncStatusOrder, a, 1) // Unknown values get middle priority
	orderB := getStatusOrder(syncStatusOrder, b, 1)
	return orderA - orderB
}

// compareHealthStatus compares health statuses using semantic ordering
func compareHealthStatus(a, b string) int {
	orderA := getStatusOrder(healthStatusOrder, a, 4) // Unknown values treated as Unknown status
	orderB := getStatusOrder(healthStatusOrder, b, 4)
	return orderA - orderB
}

// getStatusOrder returns the order value for a status, using defaultVal for unknown statuses
func getStatusOrder(orderMap map[string]int, status string, defaultVal int) int {
	s := strings.TrimSpace(status)
	if s == "" {
		return defaultVal
	}
	// Try exact match first
	if order, ok := orderMap[s]; ok {
		return order
	}
	// Fall back to case-insensitive match to tolerate API casing variations
	for k, order := range orderMap {
		if strings.EqualFold(k, s) {
			return order
		}
	}
	return defaultVal
}

// Sort sorts any slice whose element type implements Sortable using semantic
// health/sync ordering. For status fields, tiebreaks by name then kind;
// for name sort, tiebreaks by kind. Uses insertion sort; efficient for small lists.
func Sort[T Sortable](items []T, config model.SortConfig) {
	if len(items) <= 1 {
		return
	}
	less := comparatorGeneric[T](config)

	for i := 1; i < len(items); i++ {
		j := i
		for j > 0 && less(items[j], items[j-1]) {
			items[j-1], items[j] = items[j], items[j-1]
			j--
		}
	}
}
