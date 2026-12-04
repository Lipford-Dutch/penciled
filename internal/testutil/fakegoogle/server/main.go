// Command server runs fakegoogle on a local port and prints its base URL
// as the first line of output. Point penciled's Google endpoints at
// <base>/o/oauth2/auth, <base>/token and <base>/calendar/v3.
package main

import (
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"

	"github.com/Lipford-Dutch/penciled/internal/testutil/fakegoogle"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:0", "listen address")
	id := flag.String("client-id", "fake-client", "OAuth client id")
	secret := flag.String("client-secret", "fake-secret", "OAuth client secret")
	flag.Parse()
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Fprintf(os.Stdout, "http://%s\n", ln.Addr())
	log.Fatal(http.Serve(ln, fakegoogle.New(*id, *secret).Handler()))
}
