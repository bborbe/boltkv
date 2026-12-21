// Copyright (c) 2024 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package boltkv_test

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bborbe/errors"
	libkv "github.com/bborbe/kv"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	bolt "go.etcd.io/bbolt"

	"github.com/bborbe/boltkv"
)

// TestHoldFlockHelper is re-executed as a subprocess by the OpenFile
// cancellation test. It holds the bbolt file lock until killed.
func TestHoldFlockHelper(t *testing.T) {
	path := os.Getenv("BOLTKV_TEST_HOLD_FLOCK")
	if path == "" {
		return
	}
	db, err := bolt.Open(path, 0600, nil)
	if err != nil {
		fmt.Fprintf(os.Stderr, "hold flock: %v\n", err)
		os.Exit(1)
	}
	defer db.Close()
	fmt.Println("locked")
	select {}
}

var _ = Describe("DB", func() {
	var ctx context.Context
	var err error
	var db boltkv.DB
	BeforeEach(func() {
		ctx = context.Background()
	})
	Context("OpenFile", func() {
		var file *os.File
		BeforeEach(func() {
			file, err = os.CreateTemp("", "")
			Expect(err).To(BeNil())
		})
		JustBeforeEach(func() {
			db, err = boltkv.OpenFile(ctx, file.Name())
		})
		AfterEach(func() {
			_ = db.Close()
			_ = os.Remove(file.Name())
		})
		It("returns no error", func() {
			Expect(err).To(BeNil())
		})
	})
	Context("OpenFile when another process holds the flock", func() {
		It("returns an error within 1s when ctx is cancelled", func() {
			dbPath := filepath.Join(GinkgoT().TempDir(), "bolt.db")
			stopHolder := startFlockHolder(dbPath)
			defer stopHolder()

			cancelCtx, cancel := context.WithCancel(context.Background())
			defer cancel()
			time.AfterFunc(100*time.Millisecond, cancel)
			started := time.Now()
			_, openErr := boltkv.OpenFile(cancelCtx, dbPath)
			Expect(openErr).To(HaveOccurred())
			Expect(errors.Is(openErr, context.Canceled)).To(BeTrue())
			Expect(time.Since(started)).To(BeNumerically("<", time.Second))
		})
		It("returns ErrTimeout promptly when Options.Timeout expires", func() {
			dbPath := filepath.Join(GinkgoT().TempDir(), "bolt.db")
			stopHolder := startFlockHolder(dbPath)
			defer stopHolder()

			started := time.Now()
			_, openErr := boltkv.OpenFile(
				context.Background(),
				dbPath,
				func(options *bolt.Options) {
					options.Timeout = 150 * time.Millisecond
				},
			)
			Expect(openErr).To(HaveOccurred())
			Expect(errors.Is(openErr, bolt.ErrTimeout)).To(BeTrue())
			Expect(time.Since(started)).To(BeNumerically("<", time.Second))
		})
	})
	Context("OpenFile when the path cannot be opened", func() {
		It("returns immediately without retrying", func() {
			dbPath := filepath.Join(GinkgoT().TempDir(), "missing", "bolt.db")
			started := time.Now()
			_, openErr := boltkv.OpenFile(context.Background(), dbPath)
			Expect(openErr).To(HaveOccurred())
			Expect(errors.Is(openErr, bolt.ErrTimeout)).To(BeFalse())
			Expect(time.Since(started)).To(BeNumerically("<", 500*time.Millisecond))
		})
	})
	Context("Remove", func() {
		var file *os.File
		BeforeEach(func() {
			file, err = os.CreateTemp("", "")
			Expect(err).To(BeNil())
			db, err = boltkv.OpenFile(ctx, file.Name())
			Expect(err).To(BeNil())
		})
		AfterEach(func() {
			_ = db.Close()
			_ = os.Remove(file.Name())
		})
		It("it removes file", func() {
			Expect(db.Close()).To(BeNil())
			Expect(fileExists(file.Name())).To(BeTrue())
			Expect(db.Remove()).To(BeNil())
			Expect(fileExists(file.Name())).To(BeFalse())
		})
	})
	Context("OpenDir", func() {
		var tempDir string
		BeforeEach(func() {
			tempDir, err = os.MkdirTemp("", "")
			Expect(err).To(BeNil())
		})
		JustBeforeEach(func() {
			db, err = boltkv.OpenDir(ctx, tempDir)
		})
		AfterEach(func() {
			_ = db.Close()
			_ = os.RemoveAll(tempDir)
		})
		It("returns no error", func() {
			Expect(err).To(BeNil())
		})
		It("creates db file in directory", func() {
			dbPath := filepath.Join(tempDir, "bolt.db")
			Expect(fileExists(dbPath)).To(BeTrue())
		})
	})
	Context("OpenDir with non-existent directory", func() {
		var tempDir string
		BeforeEach(func() {
			tempDir = filepath.Join(os.TempDir(), "nonexistent", "nested")
		})
		JustBeforeEach(func() {
			db, err = boltkv.OpenDir(ctx, tempDir)
		})
		AfterEach(func() {
			if db != nil {
				_ = db.Close()
			}
			_ = os.RemoveAll(filepath.Dir(tempDir))
		})
		It("creates directory and returns no error", func() {
			Expect(err).To(BeNil())
			Expect(fileExists(tempDir)).To(BeTrue())
		})
	})
	Context("OpenTemp", func() {
		JustBeforeEach(func() {
			db, err = boltkv.OpenTemp(ctx)
		})
		AfterEach(func() {
			_ = db.Close()
			_ = db.Remove()
		})
		It("returns no error", func() {
			Expect(err).To(BeNil())
		})
		It("creates temporary file", func() {
			Expect(db.DB().Path()).ToNot(BeEmpty())
			Expect(fileExists(db.DB().Path())).To(BeTrue())
		})
	})
	Context("BoltDB-specific methods", func() {
		BeforeEach(func() {
			db, err = boltkv.OpenTemp(ctx)
			Expect(err).To(BeNil())
		})
		AfterEach(func() {
			_ = db.Close()
			_ = db.Remove()
		})
		It("provides access to underlying BoltDB", func() {
			boltDB := db.DB()
			Expect(boltDB).ToNot(BeNil())
			Expect(boltDB.Path()).ToNot(BeEmpty())
		})
		It("syncs database", func() {
			err := db.Sync()
			Expect(err).To(BeNil())
		})
	})
	Context("Transaction state management", func() {
		BeforeEach(func() {
			db, err = boltkv.OpenTemp(ctx)
			Expect(err).To(BeNil())
		})
		AfterEach(func() {
			_ = db.Close()
			_ = db.Remove()
		})
		It("detects when no transaction is open", func() {
			Expect(boltkv.IsTransactionOpen(ctx)).To(BeFalse())
		})
		It("detects open transaction during View", func() {
			err := db.View(ctx, func(ctx context.Context, tx libkv.Tx) error {
				Expect(boltkv.IsTransactionOpen(ctx)).To(BeTrue())
				return nil
			})
			Expect(err).To(BeNil())
		})
		It("detects open transaction during Update", func() {
			err := db.Update(ctx, func(ctx context.Context, tx libkv.Tx) error {
				Expect(boltkv.IsTransactionOpen(ctx)).To(BeTrue())
				return nil
			})
			Expect(err).To(BeNil())
		})
		It("prevents nested transactions in View", func() {
			err := db.View(ctx, func(ctx context.Context, tx libkv.Tx) error {
				return db.View(ctx, func(ctx context.Context, tx libkv.Tx) error {
					return nil
				})
			})
			Expect(err).ToNot(BeNil())
			Expect(errors.Is(err, libkv.TransactionAlreadyOpenError)).To(BeTrue())
		})
		It("prevents nested transactions in Update", func() {
			err := db.Update(ctx, func(ctx context.Context, tx libkv.Tx) error {
				return db.Update(ctx, func(ctx context.Context, tx libkv.Tx) error {
					return nil
				})
			})
			Expect(err).ToNot(BeNil())
			Expect(errors.Is(err, libkv.TransactionAlreadyOpenError)).To(BeTrue())
		})
	})
})

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return errors.Is(err, os.ErrNotExist) == false
}

// startFlockHolder launches a subprocess that holds the bbolt file lock on
// dbPath and returns a function that stops it.
func startFlockHolder(dbPath string) func() {
	//nolint:gosec // re-executes the test binary itself with a fixed -test.run argument
	holder := exec.Command(os.Args[0], "-test.run=^TestHoldFlockHelper$")
	holder.Env = append(os.Environ(), "BOLTKV_TEST_HOLD_FLOCK="+dbPath)
	holderOut, pipeErr := holder.StdoutPipe()
	ExpectWithOffset(1, pipeErr).To(BeNil())
	var errBuf bytes.Buffer
	holder.Stderr = &errBuf
	ExpectWithOffset(1, holder.Start()).To(Succeed())
	stop := func() {
		_ = holder.Process.Kill()
		_ = holder.Wait()
	}
	line, readErr := bufio.NewReader(holderOut).ReadString('\n')
	if readErr != nil || strings.TrimSpace(line) != "locked" {
		stop()
		Fail(fmt.Sprintf(
			"flock holder did not start: %v (stderr: %s)",
			readErr,
			errBuf.String(),
		))
	}
	return stop
}
