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
	fmt.Println(s.URL)
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt)
	<-stop
}
