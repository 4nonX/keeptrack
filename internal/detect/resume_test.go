package detect

import "testing"

func TestResumeURL(t *testing.T) {
	for _, c := range []struct{ raw, want string }{
		{"https://www.youtube.com/watch?v=dQw4w9WgXcQ&t=5s", "https://www.youtube.com/watch?t=754s&v=dQw4w9WgXcQ"},
		{"https://youtu.be/dQw4w9WgXcQ", "https://youtu.be/dQw4w9WgXcQ?t=754s"},
		{"https://www.twitch.tv/videos/123", "https://www.twitch.tv/videos/123?t=754s"},
		{"https://www.netflix.com/watch/80100172?trackId=1", "https://www.netflix.com/watch/80100172?t=754&trackId=1"},
		{"https://vimeo.com/76979871#t=3s", "https://vimeo.com/76979871#t=754s"},
		{"https://anime.example/watch/a?ep=5&t=x", "https://anime.example/watch/a?ep=5&t=x#keeptrack-t=754"},
		{"https://anime.example/watch/a#comments", "https://anime.example/watch/a#keeptrack-t=754"},
		{"https://app.example/#/watch/5", "https://app.example/#/watch/5?keeptrack-t=754"},
		{"https://app.example/#!/watch?e=5", "https://app.example/#!/watch?e=5&keeptrack-t=754"},
	} {
		got := ResumeURL(c.raw, 754)
		if got != c.want {
			t.Errorf("ResumeURL(%q) = %q, want %q", c.raw, got, c.want)
		}
		if again := ResumeURL(got, 754); again != got {
			t.Errorf("a second time gives %q", again)
		}
		if URLKey(got) != URLKey(c.raw) {
			t.Errorf("%q and %q count as different pages", got, c.raw)
		}
	}
	for _, raw := range []string{"https://app.example/#/watch/5", "https://anime.example/watch/a?ep=5&t=x"} {
		if got := CleanURL(ResumeURL(raw, 9)); got != raw {
			t.Errorf("CleanURL gives %q, want %q", got, raw)
		}
	}
	if got := ResumeURL("https://anime.example/a", 0); got != "https://anime.example/a" {
		t.Errorf("got %q", got)
	}
}
