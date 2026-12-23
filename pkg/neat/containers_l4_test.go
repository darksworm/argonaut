package neat

import "testing"

func TestL4_ContainerThatIsNotValidJSONIsDropped(t *testing.T) {
	in := `{"spec":{"containers":[{"name":"a"},{"name":b}]}}`
	want := `{"spec":{"containers":[{"name":"a"}]}}`
	if got := cleanPodContainers(in, "spec.containers"); got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}
