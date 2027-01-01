package setup

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pannier.dev/internal/catalog"
	"pannier.dev/internal/config"
	"pannier.dev/internal/engine"
	"pannier.dev/internal/pipeline"
	"pannier.dev/internal/s3"
)

func testAnswers(t *testing.T, stRoot, dataDir string) Answers {
	t.Helper()
	return Answers{
		Endpoint:       "file://" + stRoot,
		Bucket:         "bag",
		Prefix:         "cell",
		AccessKey:      "ak",
		SecretKey:      "sk",
		EnginePassword: "vault-pw",
		Surface:        "tty",
		DataDir:        dataDir,
	}
}

func seedCell(t *testing.T, st s3.ObjectStore, cfg config.File, bags []catalog.Bag) {
	t.Helper()
	now := time.Date(2026, 12, 31, 21, 0, 0, 0, time.UTC)
	if _, err := catalog.PutCell(context.Background(), st, catalog.BuildCell(cfg, now)); err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.PutBags(context.Background(), st, catalog.BuildBags(bags, now)); err != nil {
		t.Fatal(err)
	}
}

func fakeCell(endpoint, bucket, prefix string) config.File {
	return config.File{
		Engine:      engine.FakeKind,
		DataDir:     "/old",
		SelfInclude: true,
		Schedule:    config.Schedule{Backup: "0 2 * * *", PackCopy: "30 2 * * *", Check: "0 4 * * 0", Maint: "0 5 * * 0"},
		Dumps:       []config.Dump{{Name: "appdb", Kind: "postgres"}},
		Remotes: []config.Remote{{
			Name:       "off",
			Endpoint:   endpoint,
			Bucket:     bucket,
			Prefix:     prefix,
			ObjectLock: true,
			IngestCreds: &config.Creds{
				AccessKeyFile: "/old/ingest.access",
				SecretKeyFile: "/old/ingest.secret",
			},
		}},
	}
}

func TestSetupEmptyCatalogFailsClosed(t *testing.T) {
	off := t.TempDir()
	data := t.TempDir()
	st, err := s3.Open("file://"+off, "bag", "cell")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Put(context.Background(), "p-demo", strings.NewReader("pack"), 4); err != nil {
		t.Fatal(err)
	}
	_, err = Run(context.Background(), testAnswers(t, off, data), Deps{})
	if err == nil || !strings.Contains(err.Error(), "catalog-aware") {
		t.Fatalf("want catalog-aware, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(data, "pannier.yaml")); !os.IsNotExist(err) {
		t.Fatal("empty catalog must not write pannier.yaml")
	}
}

func TestSetupHydratesBagsAndPassword(t *testing.T) {
	off := t.TempDir()
	data := t.TempDir()
	st, err := s3.Open("file://"+off, "bag", "cell")
	if err != nil {
		t.Fatal(err)
	}
	cfg := fakeCell("file://"+off, "bag", "cell")
	bags := []catalog.Bag{{
		ID: "bag-seed",
		Contents: []catalog.Item{
			{ID: "self", Kind: "pannier.self", SnapshotID: "snap-self", Restorable: true},
			{ID: "appdb", Kind: "db.dump", SnapshotID: "snap-db", Restorable: true},
		},
	}}
	seedCell(t, st, cfg, bags)
	got, err := Run(context.Background(), testAnswers(t, off, data), Deps{
		Stdout:  io.Discard,
		Systemd: func() bool { return false },
	})
	if err != nil {
		t.Fatal(err)
	}
	pwPath := filepath.Join(data, "repository.password")
	stPw, err := os.Stat(pwPath)
	if err != nil {
		t.Fatal(err)
	}
	if stPw.Mode().Perm() != 0o600 {
		t.Fatalf("password mode %o", stPw.Mode().Perm())
	}
	body, err := os.ReadFile(pwPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(body)) != "vault-pw" {
		t.Fatalf("password %q", body)
	}
	loaded, err := config.Load(filepath.Join(data, "pannier.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Schedule.Backup != "0 2 * * *" {
		t.Fatalf("schedule %q", loaded.Schedule.Backup)
	}
	if loaded.LocalRepo.PasswordFile != pwPath {
		t.Fatalf("passwordFile %q", loaded.LocalRepo.PasswordFile)
	}
	if strings.Contains(loaded.LocalRepo.PasswordFile, "vault-pw") {
		t.Fatal("yaml must not hold the engine password")
	}
	for _, name := range []string{"ingest.access", "ingest.secret"} {
		p := filepath.Join(data, name)
		fi, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode().Perm() != 0o600 {
			t.Fatalf("%s mode %o", name, fi.Mode().Perm())
		}
	}
	hist := pipeline.LoadBags(data)
	if len(hist) != 1 || hist[0].ID != "bag-seed" {
		t.Fatalf("bags %+v", hist)
	}
	var sawSelf, sawDump bool
	for _, it := range hist[0].Contents {
		if it.ID == "self" && it.SnapshotID == "snap-self" {
			sawSelf = true
		}
		if it.ID == "appdb" && it.SnapshotID == "snap-db" {
			sawDump = true
		}
	}
	if !sawSelf || !sawDump {
		t.Fatalf("contents %+v", hist[0].Contents)
	}
	if got.Schedule.Backup != "0 2 * * *" {
		t.Fatalf("returned schedule %+v", got.Schedule)
	}
}

func TestSetupLookPathFakeSkipped(t *testing.T) {
	off := t.TempDir()
	data := t.TempDir()
	st, err := s3.Open("file://"+off, "bag", "cell")
	if err != nil {
		t.Fatal(err)
	}
	seedCell(t, st, fakeCell("file://"+off, "bag", "cell"), nil)
	var called []string
	_, err = Run(context.Background(), testAnswers(t, off, data), Deps{
		Stdout:  io.Discard,
		Systemd: func() bool { return false },
		LookPath: func(file string) (string, error) {
			called = append(called, file)
			return "/usr/bin/" + file, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range called {
		if c == "kopia" {
			t.Fatalf("LookPath called for kopia: %v", called)
		}
	}
}

func TestSetupLookPathMissingKopia(t *testing.T) {
	off := t.TempDir()
	data := t.TempDir()
	st, err := s3.Open("file://"+off, "bag", "cell")
	if err != nil {
		t.Fatal(err)
	}
	cfg := fakeCell("file://"+off, "bag", "cell")
	cfg.Engine = engine.Kopia
	seedCell(t, st, cfg, nil)
	_, err = Run(context.Background(), testAnswers(t, off, data), Deps{
		Stdout: io.Discard,
		LookPath: func(string) (string, error) {
			return "", os.ErrNotExist
		},
	})
	if err == nil || !strings.Contains(err.Error(), "kopia") {
		t.Fatalf("want kopia in error, got %v", err)
	}
}

func TestSetupResticLockedPacksRejected(t *testing.T) {
	off := t.TempDir()
	data := t.TempDir()
	st, err := s3.Open("file://"+off, "bag", "cell")
	if err != nil {
		t.Fatal(err)
	}
	cfg := fakeCell("file://"+off, "bag", "cell")
	cfg.Engine = engine.Restic
	seedCell(t, st, cfg, nil)
	_, err = Run(context.Background(), testAnswers(t, off, data), Deps{
		Stdout: io.Discard,
		LookPath: func(string) (string, error) {
			return "/usr/bin/restic", nil
		},
	})
	if err == nil {
		t.Fatal("restic lockedPacks must fail")
	}
	if _, err := os.Stat(filepath.Join(data, "pannier.yaml")); !os.IsNotExist(err) {
		t.Fatal("rejected restic must not write YAML")
	}
}

func TestInstallTimersNoSystemdPrintsCron(t *testing.T) {
	var buf bytes.Buffer
	sched := config.Schedule{Backup: "0 2 * * *", PackCopy: "30 2 * * *", Check: "0 4 * * 0", Maint: "0 5 * * 0"}
	if err := InstallTimers(sched, false, &buf); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if !strings.Contains(out, "0 2 * * *") {
		t.Fatalf("missing backup cron: %s", out)
	}
	low := strings.ToLower(out)
	if !strings.Contains(low, "openrc") && !strings.Contains(low, "warning") {
		t.Fatalf("want systemd/OpenRC warning: %s", out)
	}
}
