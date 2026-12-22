package detect

import "testing"

func TestHomeURL(t *testing.T) {
	for raw, want := range map[string]string{
		"https://www.crunchyroll.com/watch/abc/x?y=1#z": "https://www.crunchyroll.com/",
		"http://nas.example:8096/web/#/details":         "http://nas.example:8096/",
		"https://user:secret@tv.example/a":              "https://tv.example/",
		"https://youtu.be/dQw4w9WgXcQ":                  "https://www.youtube.com/",
		"https://m.youtube.com/watch?v=dQw4w9WgXcQ":     "https://www.youtube.com/",
		"https://music.youtube.com/watch?v=dQw4w9WgXcQ": "https://music.youtube.com/",
		"javascript:alert(1)":                           "",
		"not an address":                                "",
	} {
		if got := HomeURL(raw); got != want {
			t.Errorf("%s: got %q, want %q", raw, got, want)
		}
	}
	if got := Site("https://youtu.be/dQw4w9WgXcQ"); got != "youtube.com" {
		t.Errorf("a short link belongs to %q", got)
	}
}
