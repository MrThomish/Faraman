// Command planier is both the web interface and the agent.
package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	"golang.org/x/term"

	"github.com/MrThomish/planier/internal/agent"
	"github.com/MrThomish/planier/internal/auth"
	"github.com/MrThomish/planier/internal/collector"
	"github.com/MrThomish/planier/internal/config"
	"github.com/MrThomish/planier/internal/contract"
	"github.com/MrThomish/planier/internal/demo"
	"github.com/MrThomish/planier/internal/pki"
	"github.com/MrThomish/planier/internal/qr"
	"github.com/MrThomish/planier/internal/web"
)

// version is set when a release is built.
var version = "dev"

const usage = `Planier: a read-only web view of your infrastructure.

Usage:
  planier demo                              try it with made-up data
  planier serve -config FILE [-check]       run the web interface
  planier agent -config FILE [-check]       run an agent
  planier user add|remove|list -file FILE [-name NAME]
  planier pki init|agent|interface|web -dir DIR [-name NAME] [-hosts LIST]
  planier version

-check reads the configuration, reports problems and stops.
`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if len(os.Args) < 2 {
		// Started with a double click: show something useful.
		os.Args = append(os.Args, "demo")
	}
	var err error
	args := os.Args[2:]
	switch os.Args[1] {
	case "demo":
		err = runDemo(ctx, args)
	case "serve":
		err = runServe(ctx, args)
	case "agent":
		err = runAgent(ctx, args)
	case "user":
		err = runUser(args)
	case "pki":
		err = runPKI(args)
	case "version", "-version", "--version":
		fmt.Println("planier", describe())
	case "help", "-h", "-help", "--help":
		fmt.Print(usage)
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "planier:", err)
		os.Exit(1)
	}
}

func describe() string {
	if info, ok := debug.ReadBuildInfo(); ok && version == "dev" {
		for _, s := range info.Settings {
			if s.Key == "vcs.revision" && len(s.Value) >= 7 {
				return version + "-" + s.Value[:7]
			}
		}
	}
	return version
}

func configFlags(name string, args []string) (path string, check bool, err error) {
	f := flag.NewFlagSet(name, flag.ExitOnError)
	f.StringVar(&path, "config", "", "configuration file")
	f.BoolVar(&check, "check", false, "check the configuration and stop")
	_ = f.Parse(args)
	if path == "" {
		err = errors.New("-config is required")
	}
	return path, check, err
}

// serve runs an HTTP server until ctx ends, then lets requests finish.
func serve(ctx context.Context, server *http.Server, l net.Listener) error {
	failed := make(chan error, 1)
	go func() {
		if server.TLSConfig != nil {
			failed <- server.ServeTLS(l, "", "")
		} else {
			failed <- server.Serve(l)
		}
	}()
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	end, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return server.Shutdown(end)
}

func runAgent(ctx context.Context, args []string) error {
	path, check, err := configFlags("agent", args)
	if err != nil {
		return err
	}
	c, err := config.LoadAgent(path)
	if err != nil {
		return err
	}
	pool, cert, err := pki.Load(c.TLS.CA, c.TLS.Cert, c.TLS.Key)
	if err != nil {
		return err
	}
	if check {
		problems := 0
		for _, d := range agent.Collect(ctx, c.Name, c.Runners).Documents {
			if !report(&d) {
				problems++
			}
		}
		if problems > 0 {
			return fmt.Errorf("%d module(s) with a problem", problems)
		}
		return nil
	}
	server := agent.Server(agent.Handler(c.Name, c.Runners))
	server.TLSConfig = pki.AgentTLS(pool, cert, c.ClientName)
	l, err := net.Listen("tcp", c.Listen)
	if err != nil {
		return err
	}
	slog.Info("agent started", "version", describe(), "address", l.Addr().String(), "modules", len(c.Runners))
	return serve(ctx, server, l)
}

// report prints the state of a document, and tells whether it is right.
func report(d *contract.Document) bool {
	fmt.Printf("%s: %s\n", d.ID, d.Status)
	for _, m := range d.Messages {
		fmt.Println("  " + m["en"])
	}
	return d.Status == contract.StatusOK
}

func runServe(ctx context.Context, args []string) error {
	path, check, err := configFlags("serve", args)
	if err != nil {
		return err
	}
	c, err := config.LoadInterface(path)
	if err != nil {
		return err
	}
	users, err := auth.OpenUsers(c.UsersFile)
	if err != nil {
		return err
	}
	var agents *tls.Config
	if c.AgentTLS != (config.TLS{}) { // not needed without agent
		pool, client, err := pki.Load(c.AgentTLS.CA, c.AgentTLS.Cert, c.AgentTLS.Key)
		if err != nil {
			return err
		}
		agents = pki.ClientTLS(pool, client)
	}
	cert, err := tls.LoadX509KeyPair(c.Cert, c.Key)
	if err != nil {
		return err
	}
	var sources []collector.Source
	for _, s := range c.Sources {
		sources = append(sources, collector.Source{ID: s.ID, Name: s.Name, URL: s.URL, Runners: s.Runners})
	}
	col := collector.New(sources, agents, time.Duration(c.Refresh))
	if check {
		if c.Privacy == nil {
			fmt.Println("privacy: not given, so the page \"Your data\" names nobody. Except for private use at home, see docs/privacy.md")
		}
		col.ReadAll(ctx)
		problems := 0
		for _, s := range col.States() {
			if len(s.Runners) > 0 { // no agent has checked these modules
				for i := range s.Documents {
					if !report(&s.Documents[i].Document) {
						problems++
					}
				}
				continue
			}
			state := "ok"
			if s.Failure != collector.ReasonNone {
				state = string(s.Failure)
				problems++
			}
			fmt.Printf("%s: %s\n", s.ID, state)
		}
		if problems > 0 {
			return fmt.Errorf("%d source(s) cannot be read", problems)
		}
		return nil
	}
	handler, err := (&web.Server{Collector: col, Auth: auth.New(users), Zone: c.Location,
		Refresh: time.Duration(c.Refresh), Version: describe(), Privacy: (*web.Privacy)(c.Privacy)}).Handler()
	if err != nil {
		return err
	}
	col.Start(ctx)
	server := agent.Server(handler)
	server.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{cert}}
	l, err := net.Listen("tcp", c.Listen)
	if err != nil {
		return err
	}
	slog.Info("interface started", "version", describe(), "address", l.Addr().String(), "sources", len(sources))
	return serve(ctx, server, l)
}

func runDemo(ctx context.Context, args []string) error {
	f := flag.NewFlagSet("demo", flag.ExitOnError)
	port := f.Int("port", 8080, "port, on this machine only")
	leases := f.Int("leases", 180, "number of DHCP leases (20 to 800)")
	_ = f.Parse(args)
	d, err := demo.Start(ctx, min(max(*leases, 20), 800))
	if err != nil {
		return err
	}
	defer d.Close()
	handler, err := (&web.Server{Collector: d.Collector, Auth: auth.New(d.Users), Zone: time.Local,
		Refresh: 10 * time.Second, Version: describe(), Insecure: true, Demo: d,
		Privacy: &web.Privacy{Controller: "Example Company", Contact: "privacy@example.org", DPO: "dpo@example.org",
			LegalBasis: "legitimate-interests", LogDays: 180, Authority: "Example Authority", NoticeURL: "https://example.org/privacy"}}).Handler()
	if err != nil {
		return err
	}
	// The demonstration has a public password: it never leaves this machine.
	l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", *port))
	if err != nil {
		return fmt.Errorf("%w (choose another port with: planier demo -port 8081)", err)
	}
	user, password, _ := d.Account()
	fmt.Printf("Planier demonstration, with made-up data only.\n\n"+
		"  Open    http://localhost:%d\n  User    %s\n  Password %s\n  Code    shown on the sign-in page\n\n"+
		"Close this window or press Ctrl+C to stop.\n", l.Addr().(*net.TCPAddr).Port, user, password)
	return serve(ctx, agent.Server(handler), l)
}

func runUser(args []string) error {
	if len(args) == 0 {
		return errors.New("user: add, remove or list is expected")
	}
	f := flag.NewFlagSet("user "+args[0], flag.ExitOnError)
	file := f.String("file", "", "accounts file")
	name := f.String("name", "", "user name")
	showQR := f.Bool("qr", true, "with add, also show the account as a QR code; -qr=false suits screen readers")
	_ = f.Parse(args[1:])
	if *file == "" {
		return errors.New("-file is required")
	}
	if args[0] != "list" {
		if err := auth.CheckName(*name); err != nil {
			return err
		}
	}
	switch args[0] {
	case "list":
		names, err := auth.ListUsers(*file)
		for _, n := range names {
			fmt.Println(n)
		}
		return err
	case "remove":
		return auth.RemoveUser(*file, *name)
	case "add":
		return addUser(*file, *name, *showQR)
	}
	return fmt.Errorf("user: unknown action %q", args[0])
}

func addUser(file, name string, showQR bool) error {
	in := bufio.NewReader(os.Stdin)
	password, err := readPassword(in, "Password: ")
	if err != nil {
		return err
	}
	if err := auth.CheckPassword(password); err != nil {
		return err
	}
	again, err := readPassword(in, "Same password again: ")
	if err != nil {
		return err
	}
	if again != password {
		return errors.New("the two passwords differ")
	}
	secret := auth.NewSecret()
	link := auth.SecretURL(name, secret)
	fmt.Println("\nAdd this account to your authenticator application.")
	if fd := int(os.Stdout.Fd()); showQR && term.IsTerminal(fd) { // #nosec G115 -- a file descriptor fits
		code, err := qr.Terminal(link)
		if err != nil {
			return err
		}
		fmt.Printf("Scan this code, or type the key below it.\n\n%s\n", code)
	}
	fmt.Printf("  Key: %s\n  Link: %s\n\nKeep them secret: they give your codes to whoever has them.\nCode it shows now: ", secret, link)
	code, err := in.ReadString('\n')
	if err != nil {
		return err
	}
	if !auth.CheckCode(secret, code, time.Now()) {
		return errors.New("wrong code: nothing was saved. Check the clock of this machine and start again")
	}
	if err := auth.SetUser(file, auth.User{Name: name, Password: auth.HashPassword(password), TOTP: secret}); err != nil {
		return err
	}
	fmt.Println("Account saved.")
	return nil
}

func readPassword(in *bufio.Reader, prompt string) (string, error) {
	fmt.Print(prompt)
	if fd := int(os.Stdin.Fd()); term.IsTerminal(fd) { // #nosec G115 -- a file descriptor fits
		b, err := term.ReadPassword(fd)
		fmt.Println()
		return string(b), err
	}
	s, err := in.ReadString('\n')
	return strings.TrimRight(s, "\r\n"), err
}

func runPKI(args []string) error {
	if len(args) == 0 {
		return errors.New("pki: init, agent, interface or web is expected")
	}
	f := flag.NewFlagSet("pki "+args[0], flag.ExitOnError)
	dir := f.String("dir", "", "folder of the certificate authority")
	name := f.String("name", "", "name of the agent, or of the web certificate")
	hosts := f.String("hosts", "", "addresses and names of the machine, separated by commas")
	_ = f.Parse(args[1:])
	if *dir == "" {
		return errors.New("-dir is required")
	}
	now := time.Now()
	if args[0] == "init" {
		ca, err := pki.NewAuthority(now)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(*dir, 0o700); /* #nosec G703 -- folder chosen by the administrator */ err != nil {
			return err
		}
		return savePair(*dir, "ca", ca)
	}
	var ca pki.Pair
	var err error
	if ca.Cert, err = os.ReadFile(filepath.Join(*dir, "ca.crt")); /* #nosec G703 -- same folder */ err != nil {
		return err
	}
	if ca.Key, err = os.ReadFile(filepath.Join(*dir, "ca.key")); /* #nosec G703 -- same folder */ err != nil {
		return err
	}
	var pair pki.Pair
	switch args[0] {
	case "interface":
		*name = "planier-interface"
		pair, err = pki.NewClient(ca, *name, now)
	case "agent", "web":
		if !contract.ValidID(*name) {
			return errors.New("-name is required (lower case letters, digits and hyphens)")
		}
		pair, err = pki.NewServer(ca, *name, strings.FieldsFunc(*hosts, func(r rune) bool { return r == ',' || r == ' ' }), now)
	default:
		return fmt.Errorf("pki: unknown action %q", args[0])
	}
	if err != nil {
		return err
	}
	return savePair(*dir, *name, pair)
}

// savePair never replaces a file: a lost authority cannot be recovered.
func savePair(dir, name string, p pki.Pair) error {
	for _, one := range []struct {
		path string
		data []byte
		mode os.FileMode
	}{{filepath.Join(dir, name+".key"), p.Key, 0o600}, {filepath.Join(dir, name+".crt"), p.Cert, 0o644}} {
		f, err := os.OpenFile(one.path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, one.mode)
		if err != nil {
			return err
		}
		_, err = f.Write(one.data)
		if err = errors.Join(err, f.Close()); err != nil {
			return err
		}
		fmt.Println(one.path)
	}
	return nil
}
