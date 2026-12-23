package theme

import (
	"hash/fnv"
	"image/color"
	"strings"
)

func (p Palette) ShaColor(sha string) color.Color {
	buckets := []color.Color{p.Info, p.Accent, p.Success, p.Warning}
	key := strings.ToLower(sha)
	if len(key) > 8 {
		key = key[:8]
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(key))
	return buckets[h.Sum32()%uint32(len(buckets))]
}
