package appdelete

import (
	"reflect"
	"testing"
)

const l3CancelButton = 1

func TestL3_DeleteModalOpensOnCancelWithACascadingForegroundDelete(t *testing.T) {
	want := &AppDeleteModalState{
		Options:         AppDeleteOptions{Cascade: true, PropagationPolicy: "foreground"},
		ConfirmSelected: l3CancelButton,
	}
	if got := NewAppDeleteModalState(); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}
