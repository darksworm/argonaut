package main

import (
	"reflect"
	"testing"

	"github.com/darksworm/argonaut/pkg/api"
)

func TestResourcesCodec_DecodeReturnsWhatEncodeWasGiven(t *testing.T) {
	status, message := "Degraded", "back-off"
	want := []api.ResourceStatus{
		{Group: "apps", Kind: "Deployment", Namespace: "web", Name: "api", Version: "v1", Status: "OutOfSync", Health: &api.ResourceHealth{Status: &status, Message: &message}},
		{Kind: "Namespace", Name: "web", Version: "v1", Status: "Synced"},
	}
	got, ok := decodeResourcesJSON(encodeResourcesJSON(want))
	if !ok || !reflect.DeepEqual(got, want) {
		t.Errorf("decoded %+v (ok %v), want %+v", got, ok, want)
	}
}

func TestResourcesCodec_NoResourcesEncodeToNil(t *testing.T) {
	for _, resources := range [][]api.ResourceStatus{nil, {}} {
		if data := encodeResourcesJSON(resources); data != nil {
			t.Errorf("%#v encodes to %q, want nil", resources, data)
		}
	}
}

func TestResourcesCodec_OnlyMissingOrBrokenJSONIsNotOK(t *testing.T) {
	for data, want := range map[string]bool{"": false, "{not json": false, "{}": false, "[]": true, "null": true} {
		if _, ok := decodeResourcesJSON([]byte(data)); ok != want {
			t.Errorf("decoding %q reports ok %v, want %v", data, ok, want)
		}
	}
}
