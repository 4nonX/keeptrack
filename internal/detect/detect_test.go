package detect

import (
	"encoding/json"
	"testing"
)

func TestDetect(t *testing.T) {
	ld := func(s string) []json.RawMessage { return []json.RawMessage{json.RawMessage(s)} }
	tests := []struct {
		name            string
		page            Page
		title           string
		season, episode int
		kind            string
	}{
		{"anime title", Page{URL: "https://hianime.to/watch/frieren-beyond-journeys-end-18542?ep=107257", Title: "Watch Frieren: Beyond Journey's End Episode 5 English Subbed Online Free - HiAnime"}, "Frieren: Beyond Journey's End", 0, 5, KindAnime},
		{"id in ep parameter is not an episode", Page{URL: "https://hianime.to/watch/one-piece-100?ep=2142", Title: "Watch One Piece English Sub/Dub online Free on HiAnime.to", EpisodeHints: []string{"You are watching Episode 7"}}, "One Piece", 0, 7, KindAnime},
		{"episode only in the address", Page{URL: "https://miruro.tv/watch/CN3-AlJKViCEpCcCehkqD7FtcAYzMBtD/dad-is-a-hero-mom-is-a-spirit-im-a-reincarnator?ep=7&audio=sub", Title: "Watch Dad is a Hero, Mom is a Spirit, I'm a Reincarnator - Miruro"}, "Dad is a Hero, Mom is a Spirit, I'm a Reincarnator", 0, 7, KindAnime},
		{"the same site on another domain", Page{URL: "https://www.miruro.to/watch/Oh3xje_NCsN2kpzD0rXqFJlr561Klu3d/chiikawa?ep=36&audio=sub", Title: "Watch Chiikawa · Miruro", Heading: "Chiikawa", OGTitle: "Watch Chiikawa", OGType: "video.tv_show", SiteName: "Miruro", JSONLD: ld(`{"@type":"TVSeries","name":"Chiikawa"}`)}, "Chiikawa", 0, 36, KindAnime},
		{"bare number hint", Page{URL: "https://hianime.to/watch/one-piece-100?ep=2142", Title: "Watch One Piece English Sub/Dub online Free on HiAnime.to", EpisodeHints: []string{"1071"}}, "One Piece", 0, 1071, KindAnime},
		{"german staffel", Page{URL: "https://aniworld.to/anime/stream/attack-on-titan/staffel-2/episode-3", Title: "Episode 3 Staffel 2 von Attack on Titan | AniWorld.to - Animes gratis online ansehen"}, "Attack On Titan", 2, 3, KindAnime},
		{"json-ld episode", Page{URL: "https://www.crunchyroll.com/watch/GRX1/the-hero", Title: "Frieren The Hero - Watch on Crunchyroll", JSONLD: ld(`{"@type":"TVEpisode","name":"The Hero","episodeNumber":4,"partOfSeason":{"@type":"TVSeason","seasonNumber":1},"partOfSeries":{"@type":"TVSeries","name":"Frieren: Beyond Journey's End"}}`)}, "Frieren: Beyond Journey's End", 1, 4, KindAnime},
		{"sxe", Page{URL: "https://tv.example/severance", Title: "Severance S02E07 - Example TV", SiteName: "Example TV"}, "Severance", 2, 7, KindTV},
		{"season and episode words", Page{URL: "https://tv.example/x", Title: "Dark: Season 1, Episode 3 | Example"}, "Dark", 1, 3, KindTV},
		{"season in anime title", Page{URL: "https://anime.example/watch/1", Title: "Jujutsu Kaisen 2nd Season Episode 11"}, "Jujutsu Kaisen", 2, 11, KindAnime},
		{"url only", Page{URL: "https://shows.example/watch/the-expanse/season-3/episode-6"}, "The Expanse", 3, 6, KindTV},
		{"slug with episode", Page{URL: "https://gogoanime.example/spy-x-family-episode-12"}, "Spy X Family", 0, 12, KindAnime},
		{"episode first", Page{URL: "https://anime.example/v/9", Title: "Episode 5 - Mushishi"}, "Mushishi", 0, 5, KindAnime},
		{"japanese", Page{URL: "https://anime.example/v/9", Title: "葬送のフリーレン 第3話"}, "葬送のフリーレン", 0, 3, KindAnime},
		{"movie", Page{URL: "https://films.example/movie/the-matrix-1999", Title: "Watch The Matrix Online", OGType: "video.movie"}, "The Matrix", 0, 0, KindMovie},
		{"youtube", Page{URL: "https://www.youtube.com/watch?v=dQw4w9WgXcQ", Title: "(3) Some talk: Episode 4 - YouTube"}, "Some talk: Episode 4", 0, 0, KindVideo},
		{"plain bookmark", Page{URL: "https://go.dev/blog/routing", Title: "Routing Enhancements for Go 1.22 - The Go Programming Language"}, "Routing Enhancements for Go 1.22 - The Go Programming Language", 0, 0, KindLink},
		{"taught elements win", Page{URL: "https://odd.example/p/88", Title: "Player", PickedTitle: "Monster", PickedEpisode: "Ep. 14 of 74", HasVideo: true}, "Monster", 0, 14, KindTV},
		{"number in title stays", Page{URL: "https://anime.example/watch/2", Title: "86 Episode 3"}, "86", 0, 3, KindAnime},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := Detect(tt.page)
			if NormTitle(d.Title) != NormTitle(tt.title) || d.Season != tt.season || d.Episode != tt.episode || d.Kind != tt.kind {
				t.Errorf("got %q S%d E%d %s, want %q S%d E%d %s", d.Title, d.Season, d.Episode, d.Kind, tt.title, tt.season, tt.episode, tt.kind)
			}
		})
	}
}

func TestURLKey(t *testing.T) {
	for in, want := range map[string]string{
		"https://youtu.be/dQw4w9WgXcQ?si=abc":              "youtube.com/watch?v=dQw4w9WgXcQ",
		"https://m.youtube.com/watch?v=dQw4w9WgXcQ&t=43s":  "youtube.com/watch?v=dQw4w9WgXcQ",
		"https://www.example.com/a/?utm_source=x&id=4#top": "example.com/a?id=4",
		"https://hianime.to/watch/one-piece-100?ep=2142":   "hianime.to/watch/one-piece-100?ep=2142",
		"https://www.youtube.com/shorts/dQw4w9WgXcQ":       "youtube.com/watch?v=dQw4w9WgXcQ",
		"https://app.example.com/#/show/12":                "app.example.com#/show/12",
	} {
		if got := URLKey(in); got != want {
			t.Errorf("URLKey(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNextEpisodeURL(t *testing.T) {
	for _, tt := range []struct {
		in   string
		ep   int
		want string
	}{
		{"https://a.example/show/staffel-1/episode-5", 5, "https://a.example/show/staffel-1/episode-6"},
		{"https://a.example/show-episode-09", 9, "https://a.example/show-episode-10"},
		{"https://a.example/watch/one-piece-100?ep=2142", 5, ""},
		{"https://a.example/show/episode-5", 4, ""},
		{"https://a.example/watch/GRX1/the-hero", 5, ""},
	} {
		if got := NextEpisodeURL(tt.in, tt.ep); got != tt.want {
			t.Errorf("NextEpisodeURL(%q, %d) = %q, want %q", tt.in, tt.ep, got, tt.want)
		}
	}
}

func TestSimilarity(t *testing.T) {
	if s := Similarity("Sousou no Frieren 2nd Season", "Sousou no Frieren Season 2"); s != 1 {
		t.Errorf("ordinal seasons should match, got %v", s)
	}
	if s := Similarity("Jujutsu Kaisen Season 2", "Jujutsu Kaisen Season 3"); s > 0.75 {
		t.Errorf("different seasons too similar: %v", s)
	}
	if s := Similarity("Dark", "Dark Matter"); s > 0.7 {
		t.Errorf("different shows too similar: %v", s)
	}
}
