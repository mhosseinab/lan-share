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
	"os/exec"
	"os/signal"
	"strconv"
	"syscall"
	"time"
)

func main() {
	if err := run(os.Args[1:]); err != nil && !errors.Is(err, flag.ErrHelp) {
		log.Print(err)
		os.Exit(1)
	}
}

func run(args []string) error {
	c, err := parseConfig(args, os.Stderr)
	if err != nil {
		return err
	}
	if c.showVersion {
		fmt.Println(version)
		return nil
	}
	store, err := newStorage(c.dir)
	if err != nil {
		return fmt.Errorf("shared folder: %w", err)
	}
	listener, err := net.Listen("tcp4", net.JoinHostPort(c.bind, strconv.Itoa(c.port)))
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	defer listener.Close()
	port := listener.Addr().(*net.TCPAddr).Port
	policy, err := discoverNetwork(c.bind, port, c.basePath())
	if err != nil {
		return fmt.Errorf("network: %w", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	a := app{config: c, store: store, policy: policy, open: openDesktop, stop: stop}
	server := &http.Server{Handler: a.handler(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 32 << 10}
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	fmt.Printf("LAN Share %s\nShared folder: %s\nLocal: %s\n", version, c.dir, policy.localURL)
	for _, link := range policy.links {
		fmt.Printf("%s: %s\n", link.Name, link.URL)
	}
	if c.token == "" {
		fmt.Println("No access token: local peers can access shared files.")
	}
	fmt.Println("Stop sharing in the browser or press Ctrl+C to quit.")
	if !c.noBrowser {
		if err := openDesktop(policy.localURL); err != nil {
			log.Printf("Browser unavailable: %v", err)
		}
	}
	select {
	case err := <-done:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			_ = server.Close()
			return fmt.Errorf("shutdown: %w", err)
		}
		if err := <-done; !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	}
	return nil
}

func openDesktop(target string) error {
	cmd := exec.Command("xdg-open", target)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() {
		if err := cmd.Wait(); err != nil {
			log.Printf("Desktop opener: %v", err)
		}
	}()
	return nil
}
