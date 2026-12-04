// Command fakesmtp runs a local fake SMTP server for acceptance scripts.
package main

import (
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/Lipford-Dutch/penciled/internal/testutil/fakesmtp"
)

func main() {
	var (
		addr     = flag.String("addr", "127.0.0.1:0", "listen address")
		dir      = flag.String("dir", "", "directory to write .eml files")
		user     = flag.String("user", "", "expected AUTH PLAIN username")
		pass     = flag.String("pass", "", "expected AUTH PLAIN password")
		addrFile = flag.String("addr-file", "", "write bound host:port to this file when ready")
		refuse   = flag.Bool("refuse-data", false, "refuse DATA with 550")
	)
	flag.Parse()

	srv, err := fakesmtp.Start(fakesmtp.Options{
		Addr:       *addr,
		Dir:        *dir,
		Username:   *user,
		Password:   *pass,
		RefuseData: *refuse,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "fakesmtp: %v\n", err)
		os.Exit(1)
	}
	defer srv.Close()

	if *addrFile != "" {
		tmp := *addrFile + ".tmp"
		if err := os.WriteFile(tmp, []byte(srv.Addr()+"\n"), 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "fakesmtp: write addr-file: %v\n", err)
			os.Exit(1)
		}
		if err := os.Rename(tmp, *addrFile); err != nil {
			fmt.Fprintf(os.Stderr, "fakesmtp: rename addr-file: %v\n", err)
			os.Exit(1)
		}
	} else {
		fmt.Println(srv.Addr())
	}

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	<-sig
}
