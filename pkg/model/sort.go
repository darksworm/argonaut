package model

type SortField string

const (
	SortFieldName   SortField = "name"
	SortFieldSync   SortField = "sync"
	SortFieldHealth SortField = "health"
)

type SortDirection string

const (
	SortAsc  SortDirection = "asc"
	SortDesc SortDirection = "desc"
)

type SortConfig struct {
	Field     SortField     `json:"field"`
	Direction SortDirection `json:"direction"`
}

func DefaultSortConfig() SortConfig {
	return SortConfig{
		Field:     SortFieldName,
		Direction: SortAsc,
	}
}

func ValidSortFields() []SortField {
	return []SortField{SortFieldName, SortFieldSync, SortFieldHealth}
}

func ValidSortDirections() []SortDirection {
	return []SortDirection{SortAsc, SortDesc}
}

func IsValidSortField(s string) bool {
	for _, f := range ValidSortFields() {
		if string(f) == s {
			return true
		}
	}
	return false
}

func IsValidSortDirection(s string) bool {
	for _, d := range ValidSortDirections() {
		if string(d) == s {
			return true
		}
	}
	return false
}

func (d SortDirection) Indicator() string {
	if d == SortDesc {
		return "▼"
	}
	return "▲"
}

type SortKey struct {
	Health string
	Sync   string
	Kind   string
	Name   string
}
