package model

import "testing"

func TestCheckKey_NamesTheNamespaceOnlyWhenThereIsOne(t *testing.T) {
	empty, teamA := "", "team-a"
	for _, c := range []struct {
		appNamespace *string
		want         string
	}{{nil, "web"}, {&empty, "web"}, {&teamA, "team-a/web"}} {
		key := App{Name: "web", AppNamespace: c.appNamespace}.CheckKey()
		if key != c.want {
			t.Errorf("key %q, want %q", key, c.want)
		}
		target := CheckedAppTarget(key)
		if again := (App{Name: target.AppName, AppNamespace: target.AppNamespace}).CheckKey(); again != key {
			t.Errorf("key %q reads back as %q", key, again)
		}
	}
}
