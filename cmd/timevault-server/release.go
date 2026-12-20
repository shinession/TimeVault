package main

import (
	"errors"
	"fmt"
	"os"

	"timevault/internal/update"
)

// runReleaseKey makes the key that signs the releases of TimeVault and writes it to a new file, which stays with whoever
// releases. The public key is for releaseKeys in internal/update/sign.go.
func runReleaseKey(args []string) error {
	if len(args) != 1 {
		return errors.New("usage: timevault-server release-key <new file>")
	}
	text, public, err := update.NewReleaseKey()
	if err != nil {
		return err
	}
	f, err := os.OpenFile(args[0], os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.WriteString("# The key that signs the releases of TimeVault. Whoever has it can give a program to every computer with the client.\n" + text)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	fmt.Println("public key:", public)
	return nil
}

// runSignRelease writes a program with the signature for the version of this program, which must be the same program: the
// release script runs the program that it just built to sign itself.
func runSignRelease(args []string) error {
	if len(args) != 3 {
		return errors.New("usage: timevault-server sign-release <key file> <program> <signed program>")
	}
	text, err := os.ReadFile(args[0])
	if err != nil {
		return err
	}
	key, err := update.ParseReleaseKey(string(text))
	if err != nil {
		return err
	}
	if err := update.SignFile(args[1], args[2], version, key); err != nil {
		return err
	}
	if err := update.VerifyFile(args[2], version, update.ReleaseKeys()); err != nil {
		_ = os.Remove(args[2])
		return fmt.Errorf("the key does not belong to a public key in internal/update/sign.go, so no computer would take the program: %w", err)
	}
	fmt.Println("signed", args[2], "as", version)
	return nil
}
