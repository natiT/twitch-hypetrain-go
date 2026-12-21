package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"mime"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/natiT/twitch-hypetrain-go/internal/config"
	"github.com/natiT/twitch-hypetrain-go/internal/server"
)

const (
	configDirectoryPermissions os.FileMode = 0700
	readHeaderTimeout                      = 10 * time.Second
	shutdownTimeout                        = 5 * time.Second
)

func main() {
	if runErr := run(); runErr != nil {
		log.Fatal(runErr)
	}
}

// run serves the setup page and overlay until SIGINT/SIGTERM, then shuts the
// server down gracefully. Cancelling ctx also ends every open SSE stream and
// stops the Twitch connection, so Shutdown does not hang on them.
func run() error {
	log.Println("starting, loading config")
	configPath, dataDir, pathErr := resolvePaths()
	if pathErr != nil {
		return fmt.Errorf("could not resolve paths: %w", pathErr)
	}

	cfg, loadErr := config.Load(configPath)
	if loadErr != nil {
		return fmt.Errorf("could not load config: %w", loadErr)
	}
	log.Printf("loaded config %s, port=%d", configPath, cfg.Port)

	if mimeErr := mime.AddExtensionType(".js", "text/javascript"); mimeErr != nil {
		return fmt.Errorf("could not register .js MIME type: %w", mimeErr)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	httpServer := &http.Server{
		Addr:              fmt.Sprintf("localhost:%d", cfg.Port),
		Handler:           server.NewRouter(ctx, cfg, configPath, dataDir),
		ReadHeaderTimeout: readHeaderTimeout,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}

	serveErrors := make(chan error, 1)
	go func() { serveErrors <- httpServer.ListenAndServe() }()

	select {
	case serveErr := <-serveErrors:
		return fmt.Errorf("could not start local server: %w", serveErr)
	case <-ctx.Done():
	}

	log.Println("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	shutdownErr := httpServer.Shutdown(shutdownCtx)
	if shutdownErr != nil && !errors.Is(shutdownErr, http.ErrServerClosed) {
		return fmt.Errorf("shutting down: %w", shutdownErr)
	}
	return nil
}

// resolvePaths returns the config file path and the data directory (uploaded
// images), both next to the executable. The data directory is created lazily on
// first upload, not here.
func resolvePaths() (configPath string, dataDir string, err error) {
	executablePath, executableErr := os.Executable()
	if executableErr != nil {
		return "", "", fmt.Errorf("could not find executable: %w", executableErr)
	}

	executableDir := filepath.Dir(executablePath)
	configDir := filepath.Join(executableDir, "config")
	mkdirError := os.MkdirAll(configDir, configDirectoryPermissions)
	if mkdirError != nil {
		return "", "", fmt.Errorf("could not create config dir %s : %w", configDir, mkdirError)
	}
	return filepath.Join(configDir, "config.json"), filepath.Join(executableDir, "data"), nil
}
