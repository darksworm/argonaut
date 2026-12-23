package neat

import (
	"strings"
	"testing"
)

func TestL4_TextThatStartsLikeJSONIsReportedAsBrokenJSON(t *testing.T) {
	for _, in := range []string{"[this is not json, and not a list", "{this is not json, and not a map"} {
		out, err := Clean(in)
		if err == nil || !strings.Contains(err.Error(), "not a valid json") {
			t.Errorf("Clean(%q) error = %v, want a JSON error", in, err)
		}
		if out != in {
			t.Errorf("Clean(%q) = %q, want the input back", in, out)
		}
	}
}
