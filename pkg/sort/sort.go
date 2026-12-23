package sort

import (
	"strings"

	"github.com/darksworm/argonaut/pkg/model"
)

var syncStatusOrder = map[string]int{
	"OutOfSync": 0,
	"Unknown":   1,
	"Synced":    2,
}

var healthStatusOrder = map[string]int{
	"Degraded":    0,
	"Missing":     1,
	"Progressing": 2,
	"Suspended":   3,
	"Unknown":     4,
	"Healthy":     5,
}

type Sortable interface {
	SortKey() model.SortKey
}

func comparatorGeneric[T Sortable](config model.SortConfig) func(a, b T) bool {
	return func(a, b T) bool {
		ak := a.SortKey()
		bk := b.SortKey()
		cmp := comparePrimary(config.Field, ak, bk)

		if cmp == 0 && config.Field != model.SortFieldName {
			cmp = compareNames(ak, bk)
		}

		if cmp != 0 {
			return orderedBy(cmp, config.Direction)
		}

		cmp = strings.Compare(strings.ToLower(ak.Kind), strings.ToLower(bk.Kind))
		if cmp == 0 {
			cmp = compareNames(ak, bk)
		}

		return orderedBy(cmp, config.Direction)
	}
}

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

func orderedBy(cmp int, direction model.SortDirection) bool {
	if direction == model.SortDesc {
		return cmp > 0
	}
	return cmp < 0
}

func compareSyncStatus(a, b string) int {
	orderA := getStatusOrder(syncStatusOrder, a, 1)
	orderB := getStatusOrder(syncStatusOrder, b, 1)
	return orderA - orderB
}

func compareHealthStatus(a, b string) int {
	orderA := getStatusOrder(healthStatusOrder, a, 4)
	orderB := getStatusOrder(healthStatusOrder, b, 4)
	return orderA - orderB
}

func getStatusOrder(orderMap map[string]int, status string, defaultVal int) int {
	s := strings.TrimSpace(status)
	if s == "" {
		return defaultVal
	}
	if order, ok := orderMap[s]; ok {
		return order
	}
	for k, order := range orderMap {
		if strings.EqualFold(k, s) {
			return order
		}
	}
	return defaultVal
}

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
