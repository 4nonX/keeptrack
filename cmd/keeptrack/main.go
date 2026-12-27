// Command keeptrack is a self-hosted library that shows your progress in everything you watch.
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"keeptrack/extension"
	"keeptrack/internal/api"
	"keeptrack/internal/covers"
	"keeptrack/internal/fetch"
	"keeptrack/internal/library"
	"keeptrack/internal/meta"
	"keeptrack/internal/store"
	"keeptrack/internal/trackers"
	"keeptrack/internal/webui"
)

// version is set at build time.
var version = "dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	cmd := "serve"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	var err error
	switch cmd {
	case "serve":
		err = serve(ctx)
	case "reset-password":
		err = resetPassword(ctx, strings.Join(os.Args[2:], " "))
	case "healthcheck":
		err = healthcheck(ctx)
	case "version":
		fmt.Println(version)
	default:
		err = fmt.Errorf("unknown command %q: use serve, reset-password, healthcheck or version", cmd)
	}
	if err != nil {
		slog.Error("keeptrack stopped", "error", err)
		os.Exit(1)
	}
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func serve(ctx context.Context) error {
	allowPrivate, err := strconv.ParseBool(env("KEEPTRACK_ALLOW_PRIVATE_ADDRESSES", "false"))
	if err != nil {
		return errors.New("KEEPTRACK_ALLOW_PRIVATE_ADDRESSES must be true or false")
	}
	proxies, err := api.ParseProxies(os.Getenv("KEEPTRACK_TRUSTED_PROXIES"))
	if err != nil {
		return fmt.Errorf("KEEPTRACK_TRUSTED_PROXIES: %w", err)
	}
	art, err := covers.Open(env("KEEPTRACK_COVERS_DIR", "data/covers"))
	if err != nil {
		return fmt.Errorf("open the artwork folder: %w", err)
	}
	db, err := store.Open(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		return err
	}
	defer db.Close()
	unpacked, err := extension.Zip("keeptrack-extension/")
	if err != nil {
		return err
	}
	packed, err := extension.Zip("")
	if err != nil {
		return err
	}

	cfg := meta.DefaultConfig()
	cfg.TMDBKey = strings.TrimSpace(os.Getenv("TMDB_API_KEY"))
	for key, dst := range map[string]*string{
		"KEEPTRACK_ANILIST_URL": &cfg.AniListURL, "KEEPTRACK_TVMAZE_URL": &cfg.TVmazeURL,
		"KEEPTRACK_CINEMETA_URL": &cfg.CinemetaURL, "KEEPTRACK_TMDB_URL": &cfg.TMDBURL, "KEEPTRACK_YOUTUBE_URL": &cfg.YouTubeURL,
		"KEEPTRACK_OPENLIBRARY_URL": &cfg.OpenLibraryURL,
	} {
		*dst = strings.TrimSuffix(env(key, *dst), "/")
	}
	provider := meta.New(cfg)
	services := trackers.DefaultConfig()
	services.Version = version
	if base := os.Getenv("KEEPTRACK_TRACKERS_URL"); base != "" {
		services = services.At(base) // one stand-in for all of them, for tests
	}
	broker := api.NewBroker()
	lib := library.New(db, provider, fetch.New(allowPrivate), art, trackers.New(services, provider), broker.Publish)
	handler := api.New(db, lib, provider, art, broker, webui.Files(), api.Downloads{Unpack: unpacked, Install: packed}, version)
	handler.TrustProxies(proxies)
	code, err := handler.SetupCode(ctx)
	if err != nil {
		return err
	}
	background := make(chan struct{})
	go func() {
		defer close(background)
		lib.Run(ctx)
	}()

	srv := &http.Server{
		Addr:              env("KEEPTRACK_LISTEN", ":8080"),
		Handler:           handler.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	failed := make(chan error, 1)
	go func() { failed <- srv.ListenAndServe() }()
	slog.Info("KeepTrack is running", "address", srv.Addr, "version", version)
	if code != "" {
		slog.Info("There is no account yet. Open KeepTrack in a browser and create it with this one-time setup code", "code", code)
	}
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	// Open event streams would hold a graceful stop, so it is kept short.
	end, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	err = srv.Shutdown(end)
	if err != nil {
		err = srv.Close()
	}
	<-background // the database closes after the last lookup has stopped
	return err
}

func resetPassword(ctx context.Context, username string) error {
	fmt.Print("New password: ")
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && line == "" {
		return errors.New("no password was entered")
	}
	db, err := store.Open(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		return err
	}
	defer db.Close()
	name, err := api.ResetPassword(ctx, db, username, strings.TrimRight(line, "\r\n"))
	if err != nil {
		return err
	}
	fmt.Printf("The password of %s is changed. They have to sign in again in every browser and connect the extension again.\n", name)
	return nil
}

func healthcheck(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	_, port, ok := strings.Cut(env("KEEPTRACK_LISTEN", ":8080"), ":")
	if !ok {
		return errors.New("KEEPTRACK_LISTEN has no port")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:"+port+"/healthz", nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("the server answered %s", resp.Status)
	}
	return nil
}
