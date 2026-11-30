// Command doorward is a stdlib-only replacement for the Express home dashboard
// that proxies File Browser and ASCII Studio without changing either service.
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
	"time"

	"github.com/Brownbear2710/doorward/internal/config"
	"github.com/Brownbear2710/doorward/internal/server"
)

// version is overridden at build time:
//
//	go build -ldflags "-X main.version=1.2.3"
var version = "dev"

func main() {
	if err := run(os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}

// run wires flags and environment into a server, then blocks until the server
// fails or the process is interrupted.
func run(args []string) error {
	flagSet := flag.NewFlagSet("doorward", flag.ContinueOnError)
	printVersion := flagSet.Bool("version", false, "print version and exit")
	host := flagSet.String("host", "", "host or interface to bind (default all interfaces)")
	if err := flagSet.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if *printVersion {
		fmt.Printf("doorward %s\n", version)
		return nil
	}

	cfg := config.Load()
	handler, err := server.New(cfg)
	if err != nil {
		return err
	}

	addr := net.JoinHostPort(*host, cfg.Port)
	srv := &http.Server{
		Addr:    addr,
		Handler: server.WithLogging(handler),
		// Only a header deadline: File Browser streams large uploads and
		// downloads through this server, and Vite HMR keeps WebSocket
		// connections open indefinitely. Read/WriteTimeout would cut those.
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	displayHost := *host
	if displayHost == "" {
		displayHost = "localhost"
	}

	serverErr := make(chan error, 1)
	go func() {
		log.Printf("doorward listening on http://%s", net.JoinHostPort(displayHost, cfg.Port))
		serverErr <- srv.ListenAndServe()
	}()

	interrupted := make(chan os.Signal, 1)
	signal.Notify(interrupted, os.Interrupt)
	defer signal.Stop(interrupted)

	select {
	case err := <-serverErr:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-interrupted:
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return srv.Shutdown(ctx)
	}
}
