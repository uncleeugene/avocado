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
	"github.com/uncleeugene/avocado/session"
	"github.com/uncleeugene/avocado/telnet"
	"github.com/uncleeugene/avocado/theme"
	"github.com/uncleeugene/avocado/users"
	"github.com/uncleeugene/avocado/web"
)

// Version is avocado's version.
var Version = "0.1.0-dev"

func main() {
	path := flag.String("c", "", "the configuration file (default: $AVOCADO_CONFIG, then ./avocado.yaml)")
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

// findConfig is the file given, $AVOCADO_CONFIG, or ./avocado.yaml.
func findConfig(path string) string {
	if path != "" {
		return path
	}
	if p := os.Getenv("AVOCADO_CONFIG"); p != "" {
		return p
	}
	return "avocado.yaml"
}

func run(path string, lg *log.Logger) error {
	path = findConfig(path)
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
			if err := telnet.Serve(ctx, ln, sys.Handle); err != nil {
				errs <- fmt.Errorf("telnet: %w", err)
			}
		}()
	}
	if cfg.WebListen != "" {
		srv := &http.Server{
			Addr:              cfg.WebListen,
			Handler:           web.Handler(web.Options{Origins: cfg.WebOrigins, TrustedProxies: cfg.ProxyNets(), Handle: sys.Handle}),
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
