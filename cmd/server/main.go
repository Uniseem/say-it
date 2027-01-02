package main

import (
	"context"
	"flag"
	"github.com/Uniseem/say-it/internal/server"
	"github.com/Uniseem/say-it/web"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	addr := flag.String("listen", "127.0.0.1:27863", "HTTP listen address")
	dir := flag.String("data", ".runtime/data", "Private state directory")
	cert := flag.String("cert", "", "TLS certificate file")
	key := flag.String("key", "", "TLS private key file")
	flag.Parse()
	a, err := server.New(*dir, web.Assets())
	if err != nil {
		log.Fatal(err)
	}
	defer a.Close()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	srv := &http.Server{Addr: *addr, Handler: a, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second}
	go func() { <-ctx.Done(); srv.Close() }()
	go a.Worker(ctx)
	listener, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatalf("Cannot listen on %s (%v). Choose another address with -listen.", *addr, err)
	}
	scheme := "http"
	if *cert != "" || *key != "" {
		scheme = "https"
	}
	host, port, _ := net.SplitHostPort(listener.Addr().String())
	if ip := net.ParseIP(host); ip != nil && ip.IsUnspecified() {
		host = "127.0.0.1"
	}
	log.Printf("Say It listening at %s", listener.Addr())
	if os.Getenv("SAYIT_DEPLOYMENT") == "compose" {
		log.Print("Open the published host port in your browser to set up Say It.")
	} else {
		log.Printf("Open %s://%s/ to set up Say It.", scheme, net.JoinHostPort(host, port))
	}
	if *cert != "" || *key != "" {
		err = srv.ServeTLS(listener, *cert, *key)
	} else {
		err = srv.Serve(listener)
	}
	if err != http.ErrServerClosed {
		log.Fatal(err)
	}
}
