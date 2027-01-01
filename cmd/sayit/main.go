//go:build darwin || windows

package main

import (
	"context"
	"github.com/Uniseem/say-it/internal/desktop"
	"log"
	"os"
)

func main() {
	if len(os.Args) == 2 && os.Args[1] == "--replay-stdin" {
		if err := desktop.ReplayInput(context.Background(), os.Stdin, os.Stdout); err != nil {
			log.Fatal(err)
		}
		return
	}
	desktop.Run()
}
