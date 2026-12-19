package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	geoalpha "geo-by-alpha"
	"geo-by-alpha/internal/catalog"
	"geo-by-alpha/internal/service"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func run(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: geo-by-alpha build --source-dir DIR --output FILE | serve --config FILE")
	}
	switch args[0] {
	case "build":
		f := flag.NewFlagSet("build", flag.ContinueOnError)
		source := f.String("source-dir", "", "input directory")
		output := f.String("output", "", "output SQLite file")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		if *source == "" || *output == "" || f.NArg() != 0 {
			return fmt.Errorf("build requires --source-dir and --output")
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		_, err := catalog.Build(ctx, *source, *output)
		return err
	case "serve":
		f := flag.NewFlagSet("serve", flag.ContinueOnError)
		path := f.String("config", "", "TOML configuration file")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		if f.NArg() != 0 {
			return fmt.Errorf("unexpected arguments")
		}
		cfg, err := service.LoadConfig(*path)
		if err != nil {
			return err
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		index, err := geoalpha.Open(ctx, cfg.IndexPath, cfg.Options())
		if err != nil {
			return err
		}
		defer index.Close()
		return service.Serve(ctx, cfg.Listen, index, cfg.QueryTimeout)
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}
