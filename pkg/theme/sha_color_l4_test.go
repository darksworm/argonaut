package theme

import (
	"fmt"
	"image/color"
	"reflect"
	"testing"
)

func TestL4_ShaColorHashesOnlyTheFirstEightCharacters(t *testing.T) {
	p := p13Base()
	eighth := map[color.Color]bool{}
	for digit := range 16 {
		eighth[p.ShaColor(fmt.Sprintf("4caae2c%x", digit))] = true
		if long := fmt.Sprintf("4caae2c0%x", digit); p.ShaColor(long) != p.ShaColor("4caae2c0") {
			t.Errorf("%s and its 8-character prefix differ in colour", long)
		}
	}
	if len(eighth) < 2 {
		t.Error("the 8th character has no effect on the colour")
	}
}

func TestL4_ShaColorNeverLooksLikeAnAlarmOrFadesOut(t *testing.T) {
	p := p13Base()
	seen := map[color.Color]bool{}
	for i := range 500 {
		seen[p.ShaColor(fmt.Sprintf("%08x", i))] = true
	}
	want := map[color.Color]bool{p.Info: true, p.Accent: true, p.Success: true, p.Warning: true}
	if !reflect.DeepEqual(seen, want) {
		t.Errorf("colours used = %v, want %v", seen, want)
	}
}
