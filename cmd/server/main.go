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
	"time"
)

func main() {
	addr := flag.String("listen", "127.0.0.1:8790", "HTTP listen address")
	dir := flag.String("data", ".runtime/data", "Private state directory")
	cert := flag.String("cert", "", "TLS certificate file")
	key := flag.String("key", "", "TLS private key file")
	flag.Parse()
	a, err := server.New(*dir, web.Assets())
	if err != nil {
		log.Fatal(err)
	}
	defer a.Close()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	srv := &http.Server{Addr: *addr, Handler: a, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second}
	go func() { <-ctx.Done(); srv.Close() }()
	go a.Worker(ctx)
	listener, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("Say It listening at %s", listener.Addr())
	if *cert != "" || *key != "" {
		err = srv.ServeTLS(listener, *cert, *key)
	} else {
		err = srv.Serve(listener)
	}
	if err != http.ErrServerClosed {
		log.Fatal(err)
	}
}
