// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"syscall"

	"deskflow-go/internal/desktop"
	"deskflow-go/internal/protocol"
	"deskflow-go/internal/share"
	"deskflow-go/internal/transport"
)

func main() {
	logger := log.New(os.Stderr, "deskflow-go ", log.LstdFlags)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], logger); err != nil && !errors.Is(err, flag.ErrHelp) {
		logger.Print(err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, logger *log.Logger) error {
	if len(args) == 0 {
		usage()
		return errors.New("select a command")
	}
	switch args[0] {
	case "server":
		return server(ctx, args[1:], logger)
	case "client":
		return client(ctx, args[1:], logger)
	case "cert":
		return certificate(args[1:])
	case "help", "-h", "--help":
		usage()
		return nil
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "Usage: deskflow-go <server|client|cert> [options]")
	fmt.Fprintln(os.Stderr, "Run deskflow-go <command> -h for command options.")
}

type securityFlags struct {
	cert, key, pins *string
	plain           *bool
}

func tlsFlags(flags *flag.FlagSet, pinFlag string) securityFlags {
	return securityFlags{
		cert:  flags.String("cert", "", "TLS certificate PEM path"),
		key:   flags.String("key", "", "TLS private key PEM path"),
		pins:  flags.String(pinFlag, "", "comma-separated SHA-256 peer certificate fingerprints"),
		plain: flags.Bool("plain", false, "use an unencrypted connection"),
	}
}

func (s securityFlags) validatePlain() error {
	if *s.plain && (*s.cert != "" || *s.key != "" || *s.pins != "") {
		return errors.New("-plain cannot be combined with TLS credentials")
	}
	return nil
}

func server(ctx context.Context, args []string, logger *log.Logger) error {
	flags := flag.NewFlagSet("server", flag.ContinueOnError)
	address := flags.String("listen", ":24800", "TCP listen address")
	layoutPath := flags.String("layout", "layout.json", "screen layout JSON path")
	magic := flags.String("protocol", protocol.MagicBarrier, "hello protocol name (Barrier or Synergy)")
	clipboard := flags.Bool("clipboard", false, "share the plain-text clipboard")
	unverified := flags.Bool("allow-unverified-clients", false, "allow TLS clients without certificate verification")
	security := tlsFlags(flags, "trust-client")
	if err := parse(flags, args); err != nil {
		return err
	}
	if *magic != protocol.MagicBarrier && *magic != protocol.MagicSynergy {
		return errors.New("-protocol must be Barrier or Synergy")
	}
	if err := security.validatePlain(); err != nil {
		return err
	}
	var config *tls.Config
	if !*security.plain {
		pins, err := transport.ParsePins(*security.pins)
		if err != nil {
			return err
		}
		config, err = transport.ServerConfig(*security.cert, *security.key, pins, *unverified)
		if err != nil {
			return err
		}
	} else if *unverified {
		return errors.New("-allow-unverified-clients applies to TLS only")
	}
	layout, err := share.LoadLayout(*layoutPath)
	if err != nil {
		return err
	}
	device, err := desktop.Open(*clipboard)
	if err != nil {
		return err
	}
	defer device.Close()
	listener, err := net.Listen("tcp", *address)
	if err != nil {
		return err
	}
	defer listener.Close()
	if config != nil {
		listener = tls.NewListener(listener, config)
	}
	logger.Printf("listening on %s as %q", listener.Addr(), layout.Primary)
	return share.Serve(ctx, listener, device, layout, *magic, *clipboard, logger)
}

func client(ctx context.Context, args []string, logger *log.Logger) error {
	flags := flag.NewFlagSet("client", flag.ContinueOnError)
	address := flags.String("server", "127.0.0.1:24800", "server TCP address")
	name := flags.String("name", "", "screen name in the server layout")
	clipboard := flags.Bool("clipboard", false, "share the plain-text clipboard")
	once := flags.Bool("once", false, "exit on disconnection")
	security := tlsFlags(flags, "trust-server")
	if err := parse(flags, args); err != nil {
		return err
	}
	if !share.ValidName(*name) {
		return errors.New("invalid or missing -name")
	}
	if err := security.validatePlain(); err != nil {
		return err
	}
	var config *tls.Config
	if !*security.plain {
		pins, err := transport.ParsePins(*security.pins)
		if err != nil {
			return err
		}
		config, err = transport.ClientConfig(*security.cert, *security.key, pins)
		if err != nil {
			return err
		}
	}
	device, err := desktop.Open(*clipboard)
	if err != nil {
		return err
	}
	defer device.Close()
	return share.Connect(ctx, *address, *name, config, device, *clipboard, !*once, logger)
}

func certificate(args []string) error {
	flags := flag.NewFlagSet("cert", flag.ContinueOnError)
	cert := flags.String("cert", "deskflow.pem", "certificate PEM path")
	key := flags.String("key", "deskflow.key", "private key PEM path")
	name := flags.String("name", "deskflow-go", "certificate common name")
	printOnly := flags.Bool("fingerprint", false, "print an existing certificate's SHA-256 fingerprint")
	if err := parse(flags, args); err != nil {
		return err
	}
	if !*printOnly {
		if err := transport.Generate(*cert, *key, *name); err != nil {
			return err
		}
	}
	value, err := transport.Fingerprint(*cert)
	if err == nil {
		fmt.Println(value)
	}
	return err
}

func parse(flags *flag.FlagSet, args []string) error {
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected argument %q", flags.Arg(0))
	}
	return nil
}
