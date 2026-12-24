// Typod is a podcast player. This server fetches the podcast feeds and serves
// them along with the web page that plays them.
package main

import (
	"context"
	"embed"
	"errors"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/pglevy/typod/internal/library"
	"github.com/pglevy/typod/internal/web"
)

// The frontend, built by `npm run build`. dist/.gitkeep is committed so that
// this compiles before the first build.
//
//go:embed all:dist
var embedded embed.FS

func main() {
	listURL := os.Getenv("FEED_GIST_URL")
	if listURL == "" {
		log.Fatal("FEED_GIST_URL is not set")
	}
	port := os.Getenv("PORT")
	if port == "" {
		port = "3000"
	}
	dist, err := fs.Sub(embedded, "dist")
	if err != nil {
		log.Fatal(err)
	}

	lib := library.New(listURL)
	go lib.Current() // get a head start while the page loads

	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           web.Handler(lib, dist),
		ReadHeaderTimeout: 10 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		<-ctx.Done()
		stop() // a second Ctrl-C quits immediately
		timeout, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		srv.Shutdown(timeout)
	}()

	log.Printf("listening on http://localhost:%s", port)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
	<-stopped
}
