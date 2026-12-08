// avocado is a bulletin board system for the FidoNet node suite: callers
// reach it by telnet or in a browser, on a terminal drawn the old way.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/uncleeugene/avocado/config"
	"github.com/uncleeugene/avocado/msgs"
	"github.com/uncleeugene/avocado/session"
	"github.com/uncleeugene/avocado/telnet"
	"github.com/uncleeugene/avocado/theme"
	"github.com/uncleeugene/avocado/users"
	"github.com/uncleeugene/avocado/web"
)

// Version is avocado's version.
var Version = "0.4.2"

func main() {
	path := flag.String("c", "", "the configuration file: avocado.yaml or the node's node.yaml (default: $AVOCADO_CONFIG, $FTN_CONFIG, ./avocado.yaml, then node.yaml in ~/.config/ftn and /etc/ftn)")
	version := flag.Bool("version", false, "print the version and exit")
	flag.Parse()
	if *version {
		fmt.Println("avocado", Version)
		return
	}
	lg := log.New(os.Stderr, "", log.LstdFlags)
	session.Version = Version
	if err := run(*path, lg); err != nil {
		lg.Fatal(err)
	}
}

func run(path string, lg *log.Logger) error {
	if path == "" {
		var err error
		if path, err = config.Find(); err != nil {
			return err
		}
	}
	cfg, err := config.Load(path)
	if err != nil {
		return err
	}
	lg.Printf("avocado %s, configuration %s", Version, path)
	db, err := users.Open(filepath.Join(cfg.DataDir, "users.sqlite"))
	if err != nil {
		return err
	}
	defer db.Close()
	th, err := theme.Open(cfg.Theme, cfg.Language)
	if err != nil {
		return err
	}
	sys, err := session.NewSystem(cfg, db, th, lg)
	if err != nil {
		return err
	}
	if cfg.MessageBase != "" {
		mb, err := msgs.Open(cfg.MessageBase, cfg.MessageCharset)
		if err != nil {
			return fmt.Errorf("message base: %w", err)
		}
		defer mb.Close()
		sys.Msgs = mb
		lg.Printf("message base %s", cfg.MessageBase)
		isUser := func(name string) bool { _, err := sys.Users.ByName(name); return err == nil }
		if moved, err := mb.SetPrivate(cfg.PrivateArea, cfg.Addresses, isUser); err != nil {
			lg.Printf("private area %s: %v; no private messages", cfg.PrivateArea, err)
		} else if moved > 0 {
			lg.Printf("private area %s: moved %d private messages there from netmail", cfg.PrivateArea, moved)
		}
		// What was posted in the last seconds is not left for later.
		defer sys.Toss.Now()
	} else {
		lg.Printf("no message base (message_base): no message areas")
	}
	for _, a := range cfg.FileAreas {
		if fi, err := os.Stat(a.Path); err != nil {
			lg.Printf("file area %s: %v", a.Tag, err)
		} else if !fi.IsDir() {
			lg.Printf("file area %s: %s is not a folder", a.Tag, a.Path)
		}
	}
	lg.Printf("%d file areas", len(cfg.FileAreas))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	reload := make(chan os.Signal, 1)
	signal.Notify(reload, syscall.SIGHUP)
	go func() {
		for range reload {
			th, err := theme.Open(cfg.Theme, cfg.Language)
			if err == nil {
				err = sys.SetTheme(th)
			}
			if err != nil {
				lg.Printf("theme not reloaded: %v", err)
			} else {
				lg.Printf("theme reloaded")
			}
		}
	}()

	var wg sync.WaitGroup
	errs := make(chan error, 2)
	if cfg.TelnetListen != "" {
		ln, err := net.Listen("tcp", cfg.TelnetListen)
		if err != nil {
			return fmt.Errorf("telnet: %w", err)
		}
		lg.Printf("telnet on %s", ln.Addr())
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := telnet.Serve(ctx, ln, telnet.Options{ProxyProtocol: cfg.TelnetProxyProtocol,
				Trusted: cfg.ProxyNets(), Logf: lg.Printf}, sys.Handle); err != nil {
				errs <- fmt.Errorf("telnet: %w", err)
			}
		}()
	}
	if cfg.WebListen != "" {
		srv := &http.Server{
			Addr: cfg.WebListen,
			Handler: web.Handler(web.Options{Origins: cfg.WebOrigins, TrustedProxies: cfg.ProxyNets(), Handle: sys.Handle,
				Downloads: sys.Files}),
			ReadHeaderTimeout: 10 * time.Second,
		}
		ln, err := net.Listen("tcp", cfg.WebListen)
		if err != nil {
			return fmt.Errorf("web: %w", err)
		}
		lg.Printf("browser terminal on http://%s", ln.Addr())
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errs <- fmt.Errorf("web: %w", err)
			}
		}()
		go func() {
			<-ctx.Done()
			c, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			srv.Shutdown(c)
		}()
	}
	if cfg.TelnetListen == "" && cfg.WebListen == "" {
		return errors.New("telnet_listen and web_listen are both off: nobody could call")
	}
	select {
	case <-ctx.Done():
		lg.Printf("stopping")
	case err := <-errs:
		stop()
		return err
	}
	wg.Wait()
	return nil
}
