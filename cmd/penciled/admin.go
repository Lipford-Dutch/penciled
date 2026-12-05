package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"

	"github.com/Lipford-Dutch/penciled/internal/admin"
	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/store"
	"os/signal"
	"syscall"
)

// adminPasswordReader is overridden in tests to supply passwords without a TTY.
var adminPasswordReader io.Reader

func cmdAdmin(gf globalFlags, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("admin", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&gf.dataDir, "data", gf.dataDir, "data folder")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return exitUsage
	}
	if len(pos) != 1 || pos[0] != "password" {
		fmt.Fprintln(stderr, "usage: penciled admin password [--data <dir>]")
		return exitUsage
	}

	pw, err := readNewPassword(stdout, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "penciled: admin password: %v\n", err)
		return exitError
	}
	if err := admin.ValidatePassword(pw); err != nil {
		fmt.Fprintf(stderr, "penciled: admin password: %v\n", err)
		return exitError
	}

	dir := config.DataDir(gf.dataDir)
	st, err := store.Open(context.Background(), dir)
	if err != nil {
		fmt.Fprintf(stderr, "penciled: admin password: %v\n", err)
		return exitError
	}
	defer st.Close()

	if err := admin.SetPassword(context.Background(), dir, st, pw); err != nil {
		fmt.Fprintf(stderr, "penciled: admin password: %v\n", err)
		return exitError
	}
	fmt.Fprintln(stdout, "owner password updated; all admin sessions signed out")
	return exitOK
}

func readNewPassword(stdout, stderr io.Writer) (string, error) {
	if adminPasswordReader != nil {
		return readPipedPassword(adminPasswordReader)
	}
	info, err := os.Stdin.Stat()
	if err != nil {
		return "", err
	}
	if info.Mode()&os.ModeCharDevice == 0 {
		return readPipedPassword(os.Stdin)
	}
	return readTTYPassword(stderr)
}

func readPipedPassword(r io.Reader) (string, error) {
	sc := bufio.NewScanner(r)
	if !sc.Scan() {
		if err := sc.Err(); err != nil {
			return "", err
		}
		return "", errors.New("no password provided on stdin")
	}
	first := strings.TrimRight(sc.Text(), "\r\n")
	if sc.Scan() {
		second := strings.TrimRight(sc.Text(), "\r\n")
		if second != "" && second != first {
			return "", errors.New("passwords do not match")
		}
	}
	return first, sc.Err()
}

func readTTYPassword(promptOut io.Writer) (string, error) {
	// Never show a password as it is typed. Where typing cannot be hidden
	// (the Docker image has no stty), say how to give it on standard input.
	if err := setEcho(false); err != nil {
		return "", errors.New("cannot hide what you type on this terminal, so nothing was read. " +
			"Give the password on standard input instead: printf '%s\\n' 'your password' | penciled admin password " +
			"(with Docker: printf '%s\\n' 'your password' | docker compose exec -T penciled /penciled admin password)")
	}
	defer func() { _ = setEcho(true) }()
	// Ctrl-C at the prompt must not leave the terminal with typing hidden.
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	defer func() { signal.Stop(sig); close(sig) }()
	go func() {
		if _, ok := <-sig; ok {
			_ = setEcho(true)
			fmt.Fprintln(promptOut)
			os.Exit(130)
		}
	}()

	br := bufio.NewReader(os.Stdin)
	fmt.Fprint(promptOut, "New password: ")
	p1, err := br.ReadString('\n')
	fmt.Fprintln(promptOut)
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	fmt.Fprint(promptOut, "Confirm password: ")
	p2, err := br.ReadString('\n')
	fmt.Fprintln(promptOut)
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	p1 = strings.TrimRight(p1, "\r\n")
	p2 = strings.TrimRight(p2, "\r\n")
	if p1 != p2 {
		return "", errors.New("passwords do not match")
	}
	return p1, nil
}

// setEcho turns terminal echo on or off; a variable so tests can stand in
// for a terminal without stty.
var setEcho = sttyEcho

func sttyEcho(on bool) error {
	arg := "echo"
	if !on {
		arg = "-echo"
	}
	cmd := exec.Command("stty", arg)
	cmd.Stdin = os.Stdin
	return cmd.Run()
}
