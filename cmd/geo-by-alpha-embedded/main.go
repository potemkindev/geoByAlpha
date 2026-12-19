package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"geo-by-alpha/embedded"
	"geo-by-alpha/internal/service"
)

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string, output io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: %s serve [--config FILE] [--listen ADDR] | version", filepath.Base(os.Args[0]))
	}
	switch args[0] {
	case "version", "--version":
		if len(args) != 1 {
			return fmt.Errorf("version takes no arguments")
		}
		index, err := open(service.DefaultConfig())
		if err != nil {
			return err
		}
		return json.NewEncoder(output).Encode(index.Metadata())
	case "serve":
		return serve(args[1:])
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func open(cfg service.Config) (*embedded.Index, error) {
	if snapshot == "" {
		return nil, fmt.Errorf("embedded snapshot is missing, build with -tags geo_embedded_data or -tags geo_word_prefix")
	}
	return embedded.Open(snapshot, cfg.Options())
}

func serve(args []string) error {
	flags := flag.NewFlagSet("serve", flag.ContinueOnError)
	path := flags.String("config", "", "TOML configuration file")
	listenAddr := flags.String("listen", defaultListen, "HTTP listen address")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected arguments")
	}
	if strings.TrimSpace(*listenAddr) == "" {
		return fmt.Errorf("listen address is empty")
	}
	cfg, err := service.LoadConfig(*path)
	if err != nil {
		return err
	}
	if *path == "" {
		cfg.Listen = defaultListen
	}
	flags.Visit(func(f *flag.Flag) {
		if f.Name == "listen" {
			cfg.Listen = *listenAddr
		}
	})
	index, err := open(cfg)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return service.Serve(ctx, cfg.Listen, index, cfg.QueryTimeout)
}
