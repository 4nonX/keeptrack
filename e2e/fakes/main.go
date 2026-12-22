// Command fakes runs the stand-in metadata services for the end-to-end test.
package main

import (
	"fmt"
	"os"
	"os/signal"

	"keeptrack/internal/fakes"
)

func main() {
	s := fakes.New()
	defer s.Close()
	s.Accounts.AniList[3] = &fakes.Listed{Status: fakes.Watching, Progress: 9, Rating: 8}
	s.Accounts.MAL[104] = &fakes.Listed{Title: "Hero Story", Status: fakes.Completed, Progress: 25}
	s.Accounts.Trakt[1] = &fakes.Listed{Kind: "shows", Title: "Dark", Year: 2017, IDs: map[string]any{"tvdb": 334824}, Seen: map[[2]int]int{{1, 1}: 1, {1, 2}: 1}}
	fmt.Println(s.URL)
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt)
	<-stop
}
