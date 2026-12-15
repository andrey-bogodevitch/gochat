package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"

	"gochat/internal/auth"
	"gochat/internal/config"
	"gochat/internal/store"
)

func readLine(reader *bufio.Reader, out io.Writer, prompt string) (string, error) {
	fmt.Fprint(out, prompt)
	line, err := reader.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	return strings.TrimSpace(line), nil
}

func readPassword(in io.Reader, reader *bufio.Reader, out io.Writer, prompt string) (string, error) {
	if file, ok := in.(*os.File); ok && term.IsTerminal(int(file.Fd())) {
		fmt.Fprint(out, prompt)
		data, err := term.ReadPassword(int(file.Fd()))
		fmt.Fprintln(out)
		if err != nil {
			return "", err
		}
		return strings.TrimSpace(string(data)), nil
	}
	return readLine(reader, out, prompt)
}

func createAdmin(ctx context.Context, cfg config.Config, in io.Reader, out io.Writer) error {
	reader := bufio.NewReader(in)
	login, err := readLine(reader, out, "Login: ")
	if err != nil {
		return err
	}
	displayName, err := readLine(reader, out, "Display name: ")
	if err != nil {
		return err
	}
	password, err := readPassword(in, reader, out, "Password: ")
	if err != nil {
		return err
	}
	confirm, err := readPassword(in, reader, out, "Confirm password: ")
	if err != nil {
		return err
	}
	if password != confirm {
		return errors.New("passwords do not match")
	}
	db, err := store.Open(ctx, cfg.Database.Path)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := db.Migrate(ctx); err != nil {
		return err
	}
	repo := store.NewAuthRepo(db)
	service := auth.NewService(repo, nil, auth.ServiceConfig{
		SessionTTL: timeDuration(cfg.Auth.SessionTTL),
		InviteTTL:  timeDuration(cfg.Auth.InviteTTL),
	})
	user, err := service.BootstrapAdmin(ctx, login, displayName, password)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "administrator %q created\n", user.Login)
	return nil
}
