// REImdall – read-only MCP server for REI3 instances.
// Command line modelled on REI3's r3 (see r3.go): one binary, config.json next to it.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"maps"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/kardianos/service"

	"reimdall/config"
	"reimdall/provision"
	"reimdall/server"
	"reimdall/tools"
	"reimdall/versionpkg"
	"reimdall/wache"
)

// Set at build time: -ldflags "-X main.appVersion=0.1.0".
var appVersion = "0.0.0-dev"

type cli struct {
	config, provision, instance, profile, pkg, db, serviceName   string
	finish, version, run, install, uninstall, start, stop, debug bool
	wache, ca                                                    string
	interval                                                     time.Duration
	noNotify                                                     bool
}

func main() {
	var c cli
	flag.StringVar(&c.config, "config", "config.json", "Location of configuration file")
	flag.StringVar(&c.provision, "provision", "", "Manage read-only roles: plan | apply | check | rotate | remove")
	flag.StringVar(&c.instance, "instance", "", "Instance name from config.json (for -provision check)")
	flag.StringVar(&c.profile, "profile", "", "Profile (default: all profiles of the version package)")
	flag.StringVar(&c.pkg, "package", "", "Version package file (default: the only package in packages/)")
	flag.StringVar(&c.db, "db", "host=/var/run/postgresql dbname=rei3", "Admin connection for apply/rotate/remove (run as postgres on the DB server)")
	flag.BoolVar(&c.finish, "finish", false, "With -provision rotate: disable the old login role after the switch")
	flag.BoolVar(&c.version, "version", false, "Print version")
	flag.BoolVar(&c.debug, "debug", false, "Log every HTTP request (combined with -run)")
	flag.BoolVar(&c.run, "run", false, "Run REImdall from within this console (see config.json)")
	flag.BoolVar(&c.install, "install", false, "Install REImdall as service (combined with -servicename to overwrite name)")
	flag.BoolVar(&c.uninstall, "uninstall", false, "Uninstall REImdall service")
	flag.BoolVar(&c.start, "start", false, "Start REImdall service")
	flag.BoolVar(&c.stop, "stop", false, "Stop REImdall service")
	flag.StringVar(&c.serviceName, "servicename", "reimdall", "Name of the service to manage")
	flag.StringVar(&c.wache, "wache", "", "Watch a REImdall server from the developer's machine: MCP URL, e.g. https://host:8443/mcp (token from REIMDALL_TOKEN)")
	flag.StringVar(&c.ca, "ca", "", "With -wache: PEM file of the server certificate")
	flag.DurationVar(&c.interval, "interval", 15*time.Second, "With -wache: polling interval")
	flag.BoolVar(&c.noNotify, "no-notify", false, "With -wache: console only, no desktop notification")
	flag.Parse()

	if c.wache != "" { // client mode: no config, paths relative to the current directory
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		err := wache.Run(ctx, wache.Options{URL: c.wache, Token: os.Getenv("REIMDALL_TOKEN"), CAFile: c.ca,
			Interval: c.interval, Notify: !c.noNotify, Version: appVersion})
		if err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
		return
	}

	// Relative paths in config.json are relative to the binary, as with REI3.
	if exe, err := os.Executable(); err == nil {
		_ = os.Chdir(filepath.Dir(exe))
	}

	var err error
	switch {
	case c.version:
		fmt.Println(appVersion)
	case c.provision != "":
		err = runProvision(context.Background(), c)
	case c.run || c.install || c.uninstall || c.start || c.stop:
		err = runService(c)
	default:
		flag.Usage()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func runProvision(ctx context.Context, c cli) error {
	pkg, err := loadPackage(c.pkg)
	if err != nil {
		return err
	}
	profiles := pkg.Profiles()
	if c.profile != "" {
		if _, ok := pkg.Inventory[c.profile]; !ok {
			return fmt.Errorf("profile %q not in package (have %s)", c.profile, strings.Join(profiles, ", "))
		}
		profiles = []string{c.profile}
	}

	if c.provision == "plan" {
		fmt.Printf("-- REImdall %s, version package REI3 %s (maxTested %s)\n", appVersion, pkg.Rei3.FeatureRelease, pkg.Rei3.MaxTested)
		for _, s := range provision.Plan(pkg, profiles) {
			if !strings.HasPrefix(s, "--") {
				s += ";"
			}
			fmt.Println(s)
		}
		return nil
	}

	if c.provision == "check" {
		return runCheck(ctx, c, pkg, profiles)
	}

	conn, err := pgx.Connect(ctx, c.db)
	if err != nil {
		return err
	}
	defer conn.Close(ctx)

	var creds []provision.Credential
	switch c.provision {
	case "apply":
		creds, err = provision.Apply(ctx, conn, pkg, profiles)
	case "rotate":
		for _, p := range profiles {
			cr, e := provision.Rotate(ctx, conn, p, c.finish)
			if e != nil {
				return e
			}
			creds = append(creds, cr...)
		}
	case "remove":
		err = provision.Remove(ctx, conn, profiles)
	default:
		return fmt.Errorf("unknown -provision mode %q", c.provision)
	}
	if err != nil {
		return err
	}
	// Passwords are printed once (stdout) for the operator to put into config.json.
	for _, cr := range creds {
		fmt.Printf("%s\t%s\t%s\n", cr.Role, cr.Password, cr.ValidUntil.Format("2006-01-02"))
	}
	fmt.Fprintf(os.Stderr, "%s done (%s)\n", c.provision, strings.Join(profiles, ", "))
	return nil
}

func runCheck(ctx context.Context, c cli, pkg *versionpkg.Package, profiles []string) error {
	cfg, err := config.Load(c.config)
	if err != nil {
		return err
	}
	in, err := cfg.Instance(c.instance)
	if err != nil {
		return err
	}
	total := 0
	for _, p := range profiles {
		cs, err := in.ConnString(p)
		if err != nil {
			return err
		}
		conn, err := pgx.Connect(ctx, cs)
		if err != nil {
			return fmt.Errorf("profile %s: %w", p, err)
		}
		findings, err := provision.Check(ctx, conn, pkg, p)
		conn.Close(ctx)
		if err != nil {
			return fmt.Errorf("profile %s: %w", p, err)
		}
		for _, f := range findings {
			fmt.Printf("%s\t%s\t%s\t%s\n", p, f.Kind, f.Object, f.Detail)
		}
		fmt.Fprintf(os.Stderr, "check %s/%s: %d finding(s), %d deny objects tested\n", in.Name, p, len(findings), len(pkg.DenyList))
		total += len(findings)
	}
	if total > 0 {
		return fmt.Errorf("%d finding(s)", total)
	}
	return nil
}

func loadPackage(path string) (*versionpkg.Package, error) {
	if path != "" {
		return versionpkg.Load(path)
	}
	all, err := versionpkg.LoadDir("packages")
	if err != nil {
		return nil, err
	}
	if len(all) != 1 {
		return nil, fmt.Errorf("found %d packages in packages/, choose one with -package", len(all))
	}
	return slices.Collect(maps.Values(all))[0], nil
}

// program implements service.Interface; the same code path serves -run and the systemd service.
type program struct {
	c      cli
	cancel context.CancelFunc
	done   chan error
}

func (p *program) Start(service.Service) error {
	cfg, err := config.Load(p.c.config)
	if err != nil {
		return err
	}
	pkgs, err := versionpkg.LoadDir(cfg.Paths.Packages)
	if err != nil {
		return err
	}
	if len(pkgs) == 0 {
		return fmt.Errorf("no version packages in %s", cfg.Paths.Packages)
	}
	for _, dir := range []string{cfg.Paths.Data, cfg.Paths.Log} {
		if dir != "" {
			if err := os.MkdirAll(dir, 0o750); err != nil {
				return err
			}
		}
	}
	deps := tools.NewDeps(cfg, pkgs)
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel, p.done = cancel, make(chan error, 1)
	go func() {
		defer deps.Close()
		err := server.Run(ctx, cfg, deps, appVersion, p.c.debug)
		if err != nil {
			log.Print(err)
		}
		p.done <- err
	}()
	return nil
}

func (p *program) Stop(service.Service) error {
	if p.cancel != nil {
		p.cancel()
		return <-p.done
	}
	return nil
}

func runService(c cli) error {
	args := []string{"-run"}
	if c.debug {
		args = append(args, "-debug")
	}
	if c.config != "config.json" {
		abs, _ := filepath.Abs(c.config)
		args = append(args, "-config", abs)
	}
	s, err := service.New(&program{c: c}, &service.Config{
		Name:        c.serviceName,
		DisplayName: "REImdall",
		Description: "Read-only MCP server for REI3 instances",
		Arguments:   args,
	})
	if err != nil {
		return err
	}
	switch {
	case c.install:
		err = s.Install()
	case c.uninstall:
		err = s.Uninstall()
	case c.start:
		err = s.Start()
	case c.stop:
		err = s.Stop()
	default:
		return s.Run()
	}
	if err == nil {
		fmt.Printf("service %s: done\n", c.serviceName)
	}
	return err
}
