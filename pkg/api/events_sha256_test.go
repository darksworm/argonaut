package api

import (
	"strings"
	"testing"
)

func TestShortenShas_Sha256ObjectNames_AreShortenedLikeSha1(t *testing.T) {
	sha256 := strings.Repeat("0123456789abcdef", 4)
	sha1 := sha256[:40]

	got := shortenShas("synced to " + sha256 + " from " + sha1)

	if want := "synced to 01234567 from 01234567"; got != want {
		t.Errorf("shortenShas = %q, want %q", got, want)
	}
}
