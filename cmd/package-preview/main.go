package main

import (
	"context"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	"my-bilibili/internal/previewbundle"
)

func main() {
	if err := command(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func command(args []string, out, stderr io.Writer) error {
	f := flag.NewFlagSet("package-preview", flag.ContinueOnError)
	f.SetOutput(stderr)
	source := f.String("source", ".", "repository source root")
	output := f.String("output", "", "fresh absolute developer .app output path")
	e2e := f.Bool("e2e", false, "include test-only automation")
	sign := f.String("sign", "", "certificate SHA-1 fingerprint (default Apple Development) or - to skip developer signing")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 0 || *output == "" {
		return fmt.Errorf("supply -output with a fresh absolute .app path")
	}
	identity, err := signingIdentity(*sign, *e2e)
	if err != nil {
		return err
	}
	if runtime.GOOS != "darwin" {
		return fmt.Errorf("developer preview packaging requires macOS")
	}
	root, err := filepath.Abs(*source)
	if err != nil {
		return err
	}
	if err = previewbundle.VerifyRuntime(); err != nil {
		return err
	}
	if err = previewbundle.Populate(*output, filepath.Join(root, "internal", "fixture", "assets")); err != nil {
		return err
	}
	if err := packageIcon(root, *output, stderr); err != nil {
		return fmt.Errorf("package app icon: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	// Make the choice of automation explicit even if GOFLAGS sets build tags.
	tags := ""
	if *e2e {
		tags = "e2e"
	}
	executable := filepath.Join(*output, "Contents", "MacOS", "my-bilibili")
	cmd := exec.CommandContext(ctx, "go", "build", "-trimpath", "-tags="+tags, "-o", executable, "./cmd/my-bilibili")
	cmd.Dir, cmd.Stdout, cmd.Stderr = root, out, stderr
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local", "GOWORK=off")
	if err = cmd.Run(); err != nil {
		return fmt.Errorf("preview build failed; incomplete fresh output retained: %w", err)
	}
	if identity != "" {
		if err := signBundle(ctx, *output, identity, stderr); err != nil {
			return fmt.Errorf("incomplete app retained, retry with a fresh -output path: %w", err)
		}
	}
	// Signing rewrites the executable. Report the hash of the delivered app.
	h, err := previewbundle.Hash(executable)
	if err == nil {
		_, err = fmt.Fprintln(out, "developer preview executable SHA256", h)
	}
	return err
}

func signingIdentity(requested string, e2e bool) (string, error) {
	if requested == "-" || e2e && requested == "" {
		return "", nil
	}
	if e2e {
		return "", fmt.Errorf("-e2e cannot use a developer signing identity")
	}
	if requested == "" {
		return "Apple Development:", nil
	}
	if _, err := hex.DecodeString(requested); len(requested) != 40 || err != nil {
		return "", fmt.Errorf("-sign requires a 40-digit hexadecimal certificate fingerprint or -")
	}
	return requested, nil
}

func signBundle(ctx context.Context, path, identity string, stderr io.Writer) error {
	sign := exec.CommandContext(ctx, "/usr/bin/codesign", "--force", "--sign", identity, "--timestamp=none", path)
	sign.Stderr = stderr
	if err := sign.Run(); err != nil {
		return fmt.Errorf("developer signing failed, check the Apple Development identity or specify -sign with its fingerprint: %w", err)
	}
	verify := exec.CommandContext(ctx, "/usr/bin/codesign", "--verify", "--strict", path)
	verify.Stderr = stderr
	if err := verify.Run(); err != nil {
		return fmt.Errorf("developer signature verification failed: %w", err)
	}
	return nil
}
