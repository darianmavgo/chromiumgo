// Command chromiumgo-secrets manages AES-256-GCM encrypted credentials stored in
// ChromiumGo's SQLite profile database (~/.chromiumgo/chromiumgo.db).
//
// Passwords are read interactively with terminal echo disabled and are never
// passed via command-line arguments or printed to stdout.
package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/darianmavgo/chromiumgo/profiles"
	"github.com/darianmavgo/chromiumgo/store"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	sub := os.Args[1]
	fs := flag.NewFlagSet(sub, flag.ExitOnError)
	profile := fs.String("profile", "", "profile directory (default $CHROMIUMGO_PROFILE or ~/.chromiumgo)")
	origin := fs.String("origin", "", "site origin (e.g. https://github.com)")
	username := fs.String("username", "", "username or email address")
	_ = fs.Parse(os.Args[2:])

	dbPath := filepath.Join(profiles.Dir(*profile), "chromiumgo.db")
	st, err := store.Open(dbPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "open store: %v\n", err)
		os.Exit(1)
	}
	defer st.Close()

	ctx := context.Background()
	switch sub {
	case "add", "set":
		if *origin == "" || *username == "" {
			fmt.Fprintln(os.Stderr, "usage: chromiumgo-secrets add --origin https://github.com --username <user>")
			os.Exit(2)
		}
		pw, err := readPasswordHidden(fmt.Sprintf("Password for %s @ %s: ", *username, *origin))
		if err != nil {
			fmt.Fprintf(os.Stderr, "read password: %v\n", err)
			os.Exit(1)
		}
		if pw == "" {
			fmt.Fprintln(os.Stderr, "aborted: empty password")
			os.Exit(1)
		}
		if err := st.SaveSecret(ctx, *origin, *username, pw); err != nil {
			fmt.Fprintf(os.Stderr, "save secret: %v\n", err)
			os.Exit(1)
		}
		norm, _ := store.NormalizeSecretOrigin(*origin)
		fmt.Printf("saved encrypted secret for %s (%s) in %s\n", norm, *username, dbPath)

	case "list", "ls":
		items, err := st.ListSecrets(ctx)
		if err != nil {
			fmt.Fprintf(os.Stderr, "list secrets: %v\n", err)
			os.Exit(1)
		}
		if len(items) == 0 {
			fmt.Println("(no saved secrets)")
			return
		}
		for _, it := range items {
			fmt.Printf("%-32s  %-28s  updated=%s\n", it.Origin, it.Username, time.Unix(it.UpdatedAt, 0).Format(time.RFC3339))
		}

	case "delete", "rm":
		if *origin == "" || *username == "" {
			fmt.Fprintln(os.Stderr, "usage: chromiumgo-secrets delete --origin https://github.com --username <user>")
			os.Exit(2)
		}
		if err := st.DeleteSecret(ctx, *origin, *username); err != nil {
			fmt.Fprintf(os.Stderr, "delete secret: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("deleted secret for %s (%s)\n", *origin, *username)

	default:
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `usage: chromiumgo-secrets <add|list|delete> [flags]
  add    --origin https://github.com --username <user>   (prompts for password securely)
  list                                                   (lists saved origins & usernames)
  delete --origin https://github.com --username <user>   (removes saved credential)`)
}

// readPasswordHidden reads a line from /dev/tty with echo disabled (pure Go, no CGO).
func readPasswordHidden(prompt string) (string, error) {
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		// Non-interactive stdin fallback (e.g. piped in tests).
		r := bufio.NewReader(os.Stdin)
		line, rerr := r.ReadString('\n')
		return strings.TrimRight(line, "\r\n"), rerr
	}
	defer tty.Close()

	_, _ = fmt.Fprint(tty, prompt)
	sttyOff := exec.Command("stty", "-echo")
	sttyOff.Stdin = tty
	_ = sttyOff.Run()
	defer func() {
		sttyOn := exec.Command("stty", "echo")
		sttyOn.Stdin = tty
		_ = sttyOn.Run()
		_, _ = fmt.Fprintln(tty)
	}()

	r := bufio.NewReader(tty)
	line, err := r.ReadString('\n')
	if err != nil && len(line) == 0 {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}
