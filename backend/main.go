package main

import (
	"context"
	"errors"
	"fmt"
	"node-herder/internal/integrations"
	"time"
	// Embed the IANA timezone database: the runtime image is distroless/static and has no
	// system tzdata, while configured weather/air-quality zones use time.LoadLocation.
	_ "time/tzdata"

	hub "node-herder/internal"
	"node-herder/store"
	"node-herder/utils"
	"os"
	"os/signal"
	"strings"
	"syscall"
)

func main() {
	args := readArgs()
	if args.healthcheck {
		os.Exit(runHealthcheck(args.port))
	}
	// Environment files are loaded before the file logger so LOGS_DIR from .env decides where
	// logs are written; messages before this point go to the console only.
	if err := prepareRuntime(); err != nil {
		fmt.Fprintf(os.Stderr, "startup failed: %v\n", err)
		os.Exit(1)
	}
	utils.InitFileLogger()
	utils.SetLogLevel(args.logLevel)
	buildVersion := resolveVersion()
	utils.LogInfof("NodeHerder %s starting", buildVersion)
	switch maintenanceMode(args) {
	case "compact":
		os.Exit(runCompact())
	case "backup":
		os.Exit(runBackup(args.backupPath, buildVersion, args.includeKeys))
	case "restore":
		os.Exit(runRestore(args.restorePath))
	}
	// A browser-staged restore (spec 103) applies before integrations bootstrap
	// or the store opens any database. Offline maintenance modes above exit
	// first, so a CLI restore takes precedence for that invocation. A failed
	// rollback is fatal: never boot on mixed old/new data.
	if applyStagedRestore() {
		os.Exit(1)
	}
	if err := run(args.port, buildVersion); err != nil {
		utils.LogErrorf("startup or shutdown failed: %v", err)
		os.Exit(1)
	}
}

// version is stamped at build time with -ldflags "-X main.version=...". The runtime
// APP_VERSION still takes precedence so existing Compose deployments keep working.
var version = "dev"

// resolveVersion returns the build version supplied by the image or the local
// environment. It falls back to the stamped value so source builds still report
// something truthful.
func resolveVersion() string {
	if runtimeVersion := strings.TrimSpace(os.Getenv("APP_VERSION")); runtimeVersion != "" {
		return runtimeVersion
	}
	return version
}

// prepareRuntime loads environment files and verifies the data and log directories.
func prepareRuntime() error {
	if err := utils.LoadEnviromentConfig(); err != nil {
		return fmt.Errorf("load environment: %w", err)
	}
	return utils.EnsureStorageDirs()
}

func run(port int, version string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return runServer(ctx, port, version)
}

type httpListener interface{ Listen() error }

func runServer(ctx context.Context, port int, version string) error {
	return runWithConnections(ctx, integrations.Bootstrap, func(ctx context.Context, connections *integrations.Service) (httpListener, error) {
		appStore, err := store.Create(ctx)
		if err != nil {
			return nil, fmt.Errorf("create store: %w", err)
		}
		h, err := hub.Register(port, appStore, ctx, hub.WithConnections(connections), hub.WithVersion(version))
		if err != nil {
			if closer, ok := appStore.(interface{ Close() error }); ok {
				if closeErr := closer.Close(); closeErr != nil {
					utils.LogWarnf("close store after server registration failed: %v", closeErr)
				}
			}
			return nil, fmt.Errorf("register server: %w", err)
		}
		return h, nil
	})
}

// Keep feature cleanup outside store/hub construction so every failure and listener exit joins it.
func runWithConnections(ctx context.Context, bootstrap func(context.Context) *integrations.Service, start func(context.Context, *integrations.Service) (httpListener, error)) (err error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	connections := bootstrap(ctx)
	defer func() {
		cancel()
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer closeCancel()
		if closeErr := connections.Close(closeCtx); closeErr != nil {
			err = errors.Join(err, closeErr)
		}
	}()
	listener, err := start(ctx, connections)
	if err != nil {
		return err
	}
	return listener.Listen()
}
