package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/rakunlabs/into"
	"github.com/rakunlabs/logi"

	"github.com/rakunlabs/kod-cafe/internal/config"
	"github.com/rakunlabs/kod-cafe/internal/invites"
	"github.com/rakunlabs/kod-cafe/internal/server"
	"github.com/rakunlabs/kod-cafe/internal/store"
	"github.com/rakunlabs/kod-cafe/internal/ticket"
)

// Set by the linker; the version goes straight into config.Version.
var (
	commit = "-"
	date   = "-"
)

const cleanEvery = 15 * time.Minute

func main() {
	if len(os.Args) > 1 && os.Args[1] == "key" {
		if err := printKey(); err != nil {
			fmt.Fprintln(os.Stderr, "kod-cafe:", err)
			os.Exit(1)
		}

		return
	}

	into.Init(run,
		into.WithLogger(logi.InitializeLog(logi.WithCaller(false))),
		into.WithMsgf("%s version:[%s] commit:[%s] date:[%s]", config.ServiceName, config.Version, commit, date),
	)
}

func printKey() error {
	key, err := ticket.NewKey()
	if err != nil {
		return err
	}

	signer, err := ticket.New(key)
	if err != nil {
		return err
	}

	fmt.Printf("ticket_key, which only this server may know:\n%s\n\nFor kod-server --key:\n%s\n", key, signer.Public())

	return nil
}

func run(ctx context.Context) error {
	cfg, err := config.Load(ctx)
	if err != nil {
		return err
	}

	signer, err := ticket.New(cfg.TicketKey)
	if err != nil {
		return err
	}
	slog.Info("tickets", "kod-server --key", signer.Public())

	st, err := store.Open(ctx, cfg.Store)
	if err != nil {
		return fmt.Errorf("init store; %w", err)
	}
	defer func() { _ = st.Close() }()

	srv, err := server.New(ctx, cfg, st, signer)
	if err != nil {
		return fmt.Errorf("init server; %w", err)
	}
	defer func() { _ = srv.Close() }()

	go clean(ctx, st)

	if err := srv.Start(ctx); err != nil {
		return fmt.Errorf("start server; %w", err)
	}

	return nil
}

// clean deletes old codes, tokens and invitations.
func clean(ctx context.Context, st *store.Store) {
	tick := time.NewTicker(cleanEvery)
	defer tick.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			if err := st.DeleteExpired(ctx, now); err != nil {
				slog.Warn("delete expired tokens", "error", err)
			}
			if err := st.DeleteOldInvitations(ctx, now.Add(-invites.Lasts)); err != nil {
				slog.Warn("delete old invitations", "error", err)
			}
		}
	}
}
