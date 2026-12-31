// Command faraman is both the web interface and the agent.
package main

import (
	"bufio"
	"cmp"
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"golang.org/x/term"

	"github.com/MrThomish/faraman"
	"github.com/MrThomish/faraman/internal/agent"
	"github.com/MrThomish/faraman/internal/auth"
	"github.com/MrThomish/faraman/internal/collector"
	"github.com/MrThomish/faraman/internal/config"
	"github.com/MrThomish/faraman/internal/contract"
	"github.com/MrThomish/faraman/internal/demo"
	"github.com/MrThomish/faraman/internal/limit"
	"github.com/MrThomish/faraman/internal/module"
	"github.com/MrThomish/faraman/internal/module/chrony"
	"github.com/MrThomish/faraman/internal/pki"
	"github.com/MrThomish/faraman/internal/qr"
	"github.com/MrThomish/faraman/internal/setup"
	"github.com/MrThomish/faraman/internal/web"
	"github.com/MrThomish/faraman/internal/webcert"
)

// version is set when a release is built.
var version = "dev"

const usage = `Faraman: a read-only web view of your infrastructure.

Usage:
  faraman demo                              try it with made-up data
  faraman setup [-qr=false] [FILE]          configure this machine with a few questions
  faraman serve -config FILE [-check]       run the web interface
  faraman agent -config FILE [-check]       run an agent
  faraman user init -config FILE            create the first administrator, or let it in again
  faraman user add|remove|list -config FILE [-name NAME] [-groups LIST]
  faraman certificate show|original -config FILE
                                            the certificate of the pages, when they cannot be opened
  faraman pki init|agent|interface|web -dir DIR [-name NAME] [-hosts LIST]
  faraman version
  faraman license                           show the licences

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
	case "setup":
		askable()
		err = runSetup(args)
	case "user":
		askable()
		err = runUser(args)
	case "certificate":
		err = runCertificate(args)
	case "pki":
		err = runPKI(args)
	case "version", "-version", "--version":
		fmt.Println("faraman", describe())
	case "license", "licence":
		fmt.Print(faraman.License, "\n\n", faraman.ThirdParty)
	case "help", "-h", "-help", "--help":
		fmt.Print(usage)
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "faraman:", err)
		os.Exit(1)
	}
}

// stdin is shared by all the questions: a second reader would miss what the
// first one has already taken.
var stdin = bufio.NewReader(os.Stdin)

// askable lets Ctrl+C end a question, which would otherwise wait for its
// answer. What is typed is shown again if a password was being asked.
func askable() {
	fd := int(os.Stdin.Fd()) // #nosec G115 -- a file descriptor fits
	state, err := term.GetState(fd)
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-stop
		if err == nil {
			_ = term.Restore(fd, state)
		}
		fmt.Println()
		os.Exit(130)
	}()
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
		if err := listenable(c.Listen); err != nil {
			return err
		}
		module.Prepare(ctx, c.Runners)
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
	server := agent.Server(agent.Handler(c.Name, describe(), c.Runners))
	server.TLSConfig = pki.AgentTLS(pool, cert, c.ClientName)
	l, err := net.Listen("tcp", c.Listen)
	if err != nil {
		return err
	}
	l = limit.Listener(l, 50) // the interface needs one connection
	slog.Info("agent started", "version", describe(), "address", l.Addr().String(), "modules", len(c.Runners))
	return serve(ctx, server, l)
}

// listenable tries the address of the configuration. The port is often in use,
// by the service that runs, or closed to the user who makes this check.
func listenable(address string) error {
	l, err := net.Listen("tcp", address)
	if err == nil {
		return l.Close()
	}
	if errors.Is(err, syscall.EADDRINUSE) || errors.Is(err, os.ErrPermission) {
		return nil
	}
	return fmt.Errorf("listen: %w", err)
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
	users, err := openAccounts(c.UsersFile, c.UsersKey)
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
	original, err := tls.LoadX509KeyPair(c.Cert, c.Key)
	if err != nil {
		return err
	}
	certificate := webcert.Open(webcert.Folder(c.UsersFile), original)
	var sources []collector.Source
	for _, s := range c.Sources {
		sources = append(sources, collector.Source{ID: s.ID, Name: s.Name, URL: s.URL, Runners: s.Runners})
	}
	col := collector.New(sources, agents, time.Duration(c.Refresh))
	if check {
		if err := listenable(c.Listen); err != nil {
			return err
		}
		if err := reportAccounts(users); err != nil {
			return err
		}
		problems := reportCertificate(certificate)
		if c.Privacy == nil {
			fmt.Println("privacy: not given, so the page \"Your data\" names nobody. Except for private use at home, see docs/privacy.md")
		}
		for _, s := range c.Sources {
			module.Prepare(ctx, s.Runners)
		}
		col.ReadAll(ctx)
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
		if c.Mail != nil {
			if err := c.Mail.Test(ctx); err != nil {
				fmt.Println("mail:", err)
				problems++
			} else {
				fmt.Println("mail: ok (nothing was sent)")
			}
		}
		if problems > 0 {
			return fmt.Errorf("%d problem(s) found", problems)
		}
		return nil
	}
	accounts := auth.New(users)
	site := &web.Server{Collector: col, Auth: accounts, Zone: c.Location, Refresh: time.Duration(c.Refresh), Version: describe(), Support: c.Support,
		Privacy: (*web.Privacy)(c.Privacy), Certificate: certificate}
	if c.Mail != nil {
		site.Mail, site.MailURL = c.Mail, c.Mail.URL
	}
	handler, err := site.Handler()
	if err != nil {
		return err
	}
	site.Start(ctx)
	accounts.Start(ctx)
	col.Start(ctx)
	server := agent.Server(handler)
	server.TLSConfig, server.ConnContext = certificate.TLS(), webcert.Context
	l, err := net.Listen("tcp", c.Listen)
	if errors.Is(err, os.ErrPermission) {
		return fmt.Errorf("%w (a port below 1024 needs a right, see \"The port\" in the installation guide)", err)
	}
	if err != nil {
		return err
	}
	l = limit.Listener(l, 400) // a browser opens six of them at most
	slog.Info("interface started", "version", describe(), "address", l.Addr().String(), "sources", len(sources))
	return serve(ctx, server, certificate.Listen(l))
}

// reportCertificate says what browsers will be shown, and counts the problems.
func reportCertificate(store *webcert.Store) (problems int) {
	now := store.State()
	c := now.Certificate.Leaf
	origin := "made from a request in the interface"
	if now.Original {
		origin = "the original one, named in the configuration"
	}
	fmt.Printf("certificate: %s\n  for %s\n  signed by %s, valid until %s\n  SHA-256 %s\n", origin, strings.Join(webcert.NamesOf(c), ", "),
		webcert.Signer(c), c.NotAfter.UTC().Format("2006-01-02 15:04 UTC"), webcert.Fingerprint(c))
	if now.Broken {
		fmt.Println("  the one made in the interface cannot be used")
		problems++
	}
	if !time.Now().Before(c.NotAfter) {
		fmt.Println("  it has expired")
		problems++
	}
	return problems
}

// runCertificate is for an administrator whose browser refuses the pages.
func runCertificate(args []string) error {
	if len(args) == 0 || !slices.Contains([]string{"show", "original"}, args[0]) {
		return errors.New("certificate: show or original is expected first")
	}
	f := flag.NewFlagSet("certificate "+args[0], flag.ExitOnError)
	path := f.String("config", "", "configuration of the interface")
	_ = f.Parse(args[1:])
	if *path == "" {
		return errors.New("-config is required")
	}
	switch args[0] {
	case "show":
		c, err := config.LoadInterface(*path)
		if err != nil {
			return err
		}
		original, err := tls.LoadX509KeyPair(c.Cert, c.Key)
		if err != nil {
			return err
		}
		reportCertificate(webcert.Open(webcert.Folder(c.UsersFile), original))
		return nil
	default: // original
		users, _, err := config.LoadAccounts(*path)
		if err != nil {
			return err
		}
		had, err := webcert.Forget(users)
		if err != nil {
			return err
		}
		if !had {
			fmt.Println("Nothing to do: the interface already keeps the original certificate.")
			return nil
		}
		fmt.Println("The certificate made in the interface is deleted. The original one serves again at once, without restart.")
		return nil
	}
}

func runDemo(ctx context.Context, args []string) error {
	f := flag.NewFlagSet("demo", flag.ExitOnError)
	port := f.Int("port", 8080, "port, on this machine only")
	leases := f.Int("leases", 180, "number of DHCP leases (20 to 800)")
	_ = f.Parse(args)
	d, err := demo.Start(ctx, describe(), min(max(*leases, 20), 800))
	if err != nil {
		return err
	}
	defer d.Close()
	accounts := auth.New(d.Users)
	accounts.Start(ctx)
	site := &web.Server{Collector: d.Collector, Auth: accounts, Zone: time.Local, Refresh: 10 * time.Second, Version: describe(),
		Insecure: true, Demo: d, Mail: d, Certificate: d.Certificate, Privacy: &web.Privacy{Controller: "Example Company", Contact: "privacy@example.org", DPO: "dpo@example.org",
			LegalBasis: "legitimate-interests", LogDays: 180, Authority: "Example Authority", NoticeURL: "https://example.org/privacy"}}
	handler, err := site.Handler()
	if err != nil {
		return err
	}
	site.Start(ctx)
	// The demonstration has a public password: it never leaves this machine.
	l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", *port))
	if err != nil {
		return fmt.Errorf("%w (choose another port with: faraman demo -port 8081)", err)
	}
	first := d.Accounts()[0]
	fmt.Printf("Faraman demonstration, with made-up data only.\n\n"+
		"  Open      http://localhost:%d\n  User      %s\n  Password  %s\n  Code      shown on the sign-in page\n\n"+
		"Close this window or press Ctrl+C to stop.\n", l.Addr().(*net.TCPAddr).Port, first[0], first[1])
	return serve(ctx, agent.Server(handler), l)
}

func openAccounts(file, keyFile string) (*auth.Users, error) {
	var key *auth.Key
	if keyFile != "" {
		var err error
		if key, err = auth.ReadKey(keyFile); err != nil {
			return nil, fmt.Errorf("%w (faraman user init creates the accounts and their key)", err)
		}
	}
	users, err := auth.OpenUsers(file, key)
	if errors.Is(err, os.ErrNotExist) {
		err = fmt.Errorf("%w (faraman user init creates the accounts and their key)", err)
	}
	return users, err
}

// reportAccounts says who can sign in and what the interface may do.
func reportAccounts(users *auth.Users) error {
	all, err := users.Read()
	if err != nil {
		return err
	}
	admins := 0
	for i := range all.Users {
		if u := &all.Users[i]; u.Role == auth.RoleAdmin && u.Ready() && !all.IsBlocked(u) {
			admins++
		}
	}
	fmt.Printf("accounts: %d, of which %d can manage them\n", len(all.Users), admins)
	switch users.Obstacle() {
	case auth.NoKey:
		fmt.Println("  the interface shows them but cannot change them: users_key is not set")
	case auth.ReadOnly:
		fmt.Println("  the interface shows them but cannot change them: users_file is read-only for this user")
	}
	return nil
}

func runSetup(args []string) error {
	f := flag.NewFlagSet("setup", flag.ExitOnError)
	container := os.Getenv("FARAMAN_CONTAINER") != "" // set by the image
	folder := "/root/faraman-authority"
	if container {
		folder = "/authority"
	}
	authority := f.String("authority", folder, "folder of the private authority, on the machine of the interface")
	showQR := f.Bool("qr", true, "also show a QR code for the first administrator; -qr=false suits screen readers")
	_ = f.Parse(args)
	if runtime.GOOS != "linux" {
		return errors.New("setup: Faraman is hosted on Linux. To try it here: faraman demo")
	}
	if os.Geteuid() != 0 && !container {
		return errors.New("setup: this must be run as root, for example with sudo")
	}
	program, err := os.Executable()
	if err != nil {
		return err
	}
	s := &setup.Setup{In: stdin, Out: os.Stdout, Password: readPassword, Authority: *authority, Program: program, Container: container,
		ChronyClosed: func() bool {
			ctx, stop := context.WithTimeout(context.Background(), 10*time.Second)
			defer stop()
			return chrony.PortClosed(ctx, chrony.System{Run: module.Command})
		},
		Admin: func(conf string) error {
			return runUser([]string{"init", "-config", conf, fmt.Sprintf("-qr=%t", *showQR)})
		},
		System: func(name string, args ...string) error {
			c := exec.Command(name, args...) // #nosec G204 -- names and arguments are chosen by the assistant
			c.Stdout, c.Stderr = os.Stdout, os.Stderr
			if err := c.Run(); err != nil {
				return fmt.Errorf("%s: %w", c, err)
			}
			return nil
		}}
	return s.Run(f.Arg(0))
}

func runUser(args []string) error {
	if len(args) == 0 || !slices.Contains([]string{"init", "add", "remove", "list"}, args[0]) {
		return errors.New("user: init, add, remove or list is expected first")
	}
	f := flag.NewFlagSet("user "+args[0], flag.ExitOnError)
	conf := f.String("config", "", "configuration of the interface, which names the accounts file and its key")
	file := f.String("file", "", "accounts file, instead of -config")
	keyFile := f.String("key", "", "key of the accounts file, with -file")
	name := f.String("name", "", "user name")
	groups := f.String("groups", "", "with add, groups of the account, separated by commas; "+auth.EveryoneGroup+" sees everything")
	showQR := f.Bool("qr", true, "with init and add, also show a QR code; -qr=false suits screen readers")
	_ = f.Parse(args[1:])
	if *conf != "" {
		var err error
		if *file, *keyFile, err = config.LoadAccounts(*conf); err != nil {
			return err
		}
	}
	if *file == "" {
		return errors.New("-config is required")
	}
	if args[0] == "init" {
		if *name == "" {
			*name = "admin"
		}
		if err := makeKey(*file, *keyFile); err != nil {
			return err
		}
	}
	if args[0] != "list" {
		if *name == "" {
			return errors.New("-name is required")
		}
		if err := auth.CheckName(*name); err != nil {
			return err
		}
	}
	var key *auth.Key
	if *keyFile != "" {
		var err error
		if key, err = auth.ReadKey(*keyFile); err != nil {
			return err
		}
	}
	users := auth.UsersAt(*file, key)
	switch args[0] {
	case "list":
		return listUsers(users)
	case "remove":
		return users.Delete(*name)
	case "init":
		all, err := users.Read()
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err == nil && all.BuiltIn() != nil {
			*name = all.BuiltIn().Name
			fmt.Printf("%s already exists. It gets a new password and a new second factor, and can sign in again.\n", *name)
		}
		fmt.Printf("Built-in administrator: %s\n", *name)
		password, secret, err := askCredentials(&auth.User{Name: *name, Role: auth.RoleAdmin}, *showQR)
		if err != nil {
			return err
		}
		if err := users.Install(*name, password, secret); err != nil {
			return err
		}
		fmt.Println("Account saved. Use it to create a personal administrator in the interface, then block it there.\nIt is let in again by itself if no other administrator can sign in.")
		return nil
	default: // add
		return addUser(users, *name, strings.FieldsFunc(*groups, func(r rune) bool { return r == ',' || r == ' ' }), *showQR)
	}
}

// makeKey creates the key at the first installation. A key that is missing
// while accounts need it was lost: a new one would not help.
func makeKey(file, keyFile string) error {
	if keyFile == "" {
		return nil
	}
	if _, err := os.Stat(keyFile); !errors.Is(err, os.ErrNotExist) { // #nosec G703 -- path given by the administrator
		return err
	}
	if _, err := auth.OpenUsers(file, nil); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%s is missing: %w", keyFile, err)
	}
	if err := auth.CreateKey(keyFile); err != nil {
		return err
	}
	fmt.Printf("New key: %s. Back it up apart from the accounts, which cannot be read without it.\n", keyFile)
	return nil
}

func listUsers(users *auth.Users) error {
	all, err := users.Read()
	if err != nil {
		return err
	}
	t := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(t, "NAME\tROLE\tSOURCES\tSTATE")
	for i := range all.Users {
		u := &all.Users[i]
		state := "active"
		switch {
		case all.IsBlocked(u):
			state = "blocked"
		case !u.Ready():
			state = "waiting for its link to be used"
		case all.Rescued(u):
			state = "active, because no other administrator can sign in"
		}
		role := string(u.Role)
		if u.BuiltIn {
			role = "admin (built-in)"
		}
		sources := strings.Join(all.Sources(u), ",")
		switch sources {
		case "":
			sources = "none"
		case auth.Everything:
			sources = "all"
		}
		fmt.Fprintf(t, "%s\t%s\t%s\t%s\n", u.Name, role, sources, state)
	}
	return t.Flush()
}

func addUser(users *auth.Users, name string, groups []string, showQR bool) error {
	user := &auth.User{Name: name, Role: auth.RoleUser}
	all, err := users.Read()
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return err
	default:
		if old := all.User(name); old != nil {
			user = old
			fmt.Printf("%s already exists. It gets a new password and a new second factor, and keeps its rights.\n", name)
		}
	}
	password, secret, err := askCredentials(user, showQR)
	if err != nil {
		return err
	}
	if err := users.Set(name, password, secret, groups); err != nil {
		return err
	}
	fmt.Println("Account saved.")
	if all, err = users.Read(); err == nil && len(all.Sources(all.User(name))) == 0 {
		fmt.Println("It sees nothing yet: an administrator gives it groups in the interface, or start again with -groups " + auth.EveryoneGroup + ".")
	}
	return err
}

// askCredentials returns the hash of the password and the second factor secret.
func askCredentials(user *auth.User, showQR bool) (password, secret string, err error) {
	fmt.Printf("At least %d characters. Under 20, mix three kinds: lower case, upper case, digits, others.\n", user.Minimum())
	if password, err = readPassword("Password: "); err != nil {
		return "", "", err
	}
	if err := user.CheckPassword(password); err != nil {
		return "", "", err
	}
	again, err := readPassword("Same password again: ")
	if err != nil {
		return "", "", err
	}
	if again != password {
		return "", "", errors.New("the two passwords differ")
	}
	secret = auth.NewSecret()
	link := auth.SecretURL(user.Name, secret)
	fmt.Println("\nAdd this account to your authenticator application.")
	if fd := int(os.Stdout.Fd()); showQR && term.IsTerminal(fd) { // #nosec G115 -- a file descriptor fits
		code, err := qr.Terminal(link)
		if err != nil {
			return "", "", err
		}
		fmt.Printf("Scan this code, or type the key below it.\n\n%s\n", code)
	}
	fmt.Printf("  Key: %s\n  Link: %s\n\nKeep them secret: they give your codes to whoever has them.\nCode it shows now: ", secret, link)
	code, err := stdin.ReadString('\n')
	if err != nil {
		return "", "", err
	}
	if !auth.CheckCode(secret, code, time.Now()) {
		return "", "", errors.New("wrong code: nothing was saved. Check the clock of this machine and start again")
	}
	return auth.HashPassword(password), secret, nil
}

func readPassword(prompt string) (string, error) {
	fmt.Print(prompt)
	if fd := int(os.Stdin.Fd()); term.IsTerminal(fd) { // #nosec G115 -- a file descriptor fits
		b, err := term.ReadPassword(fd)
		fmt.Println()
		return string(b), err
	}
	s, err := stdin.ReadString('\n')
	return strings.TrimRight(s, "\r\n"), err
}

func runPKI(args []string) error {
	if len(args) == 0 || !slices.Contains([]string{"init", "agent", "interface", "web"}, args[0]) {
		return errors.New("pki: init, agent, interface or web is expected first")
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
		*name = "faraman-interface"
		pair, err = pki.NewClient(ca, *name, now)
	default: // agent, web
		if !contract.ValidID(*name) {
			return errors.New("-name is required (lower case letters, digits and hyphens)")
		}
		pair, err = pki.NewServer(ca, *name, strings.FieldsFunc(*hosts, func(r rune) bool { return r == ',' || r == ' ' }), now)
	}
	if err != nil {
		return err
	}
	return savePair(*dir, *name, pair)
}

// savePair never replaces a file: a lost authority cannot be recovered. It
// writes both files or none, since a key is useless with another certificate.
func savePair(dir, name string, p pki.Pair) error {
	files := []struct {
		path string
		data []byte
		mode os.FileMode
	}{{filepath.Join(dir, name+".key"), p.Key, 0o600}, {filepath.Join(dir, name+".crt"), p.Cert, 0o644}}
	for _, one := range files {
		if _, err := os.Lstat(one.path); !errors.Is(err, os.ErrNotExist) { // #nosec G703 -- folder chosen by the administrator
			if name == "ca" {
				return cmp.Or(err, fmt.Errorf("%s already exists, and is never replaced: all the certificates depend on it", one.path))
			}
			return cmp.Or(err, fmt.Errorf("%s already exists, and is never replaced. To renew this certificate, first move both of its files to another folder", one.path))
		}
	}
	for _, one := range files {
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
