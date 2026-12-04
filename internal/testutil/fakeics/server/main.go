// Command server runs fakeics on a local port and prints its base URL as
// the first line of output.
//
//	go run ./internal/testutil/fakeics/server -dir feeds
package main

import (
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"

	"github.com/Lipford-Dutch/penciled/internal/testutil/fakeics"
)

func main() {
	dir := flag.String("dir", ".", "folder of .ics files to serve")
	addr := flag.String("addr", "127.0.0.1:0", "listen address")
	flag.Parse()
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Fprintf(os.Stdout, "http://%s\n", ln.Addr())
	log.Fatal(http.Serve(ln, fakeics.Handler(*dir)))
}
