// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package main_test

import (
	"errors"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	bolt "go.etcd.io/bbolt"
)

func TestStopsOnSignalWhileLocked(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "bolt.db")
	holder, err := bolt.Open(dbPath, 0600, nil)
	if err != nil {
		t.Fatalf("hold flock: %v", err)
	}
	defer holder.Close()

	binPath := filepath.Join(t.TempDir(), "bolt-bucket-list")
	build := exec.Command("go", "build", "-o", binPath, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}

	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM} {
		cmd := exec.Command(binPath, "-datadir", filepath.Dir(dbPath))
		if err := cmd.Start(); err != nil {
			t.Fatalf("start: %v", err)
		}
		time.Sleep(500 * time.Millisecond)
		started := time.Now()
		if err := cmd.Process.Signal(sig); err != nil {
			t.Fatalf("signal %v: %v", sig, err)
		}
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		var waitErr error
		select {
		case waitErr = <-done:
		case <-time.After(5 * time.Second):
			_ = cmd.Process.Kill()
			t.Fatalf("%v: process hung, no exit within 5s", sig)
		}
		elapsed := time.Since(started)
		var exitErr *exec.ExitError
		if !errors.As(waitErr, &exitErr) || exitErr.ExitCode() == 0 {
			t.Fatalf("%v: expected non-zero exit, got %v", sig, waitErr)
		}
		if elapsed > time.Second {
			t.Fatalf("%v: took %v, want < 1s", sig, elapsed)
		}
	}
}
