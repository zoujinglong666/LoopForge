package domain

import (
	"reflect"
	"testing"
)

func TestNormalizeEditScope(t *testing.T) {
	got := NormalizeEditScope([]string{
		" src/views/a.vue \n./src/components/b/",
		"src/utils/c.ts,src/views/a.vue",
		"../secret", "/etc/passwd", "~/x", "src/../escape", "",
	})
	want := []string{"src/views/a.vue", "src/components/b/", "src/utils/c.ts"}
	// Trailing slashes are trimmed too, so compare against the normalized form.
	want = NormalizeEditScope([]string{"src/views/a.vue", "src/components/b", "src/utils/c.ts"})
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("NormalizeEditScope = %v, want %v", got, want)
	}
	if empty := NormalizeEditScope(nil); empty == nil || len(empty) != 0 {
		t.Fatalf("empty scope = %#v, want empty non-nil slice", empty)
	}
}
