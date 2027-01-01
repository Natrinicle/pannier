package setup_test

import (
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
	"pannier.dev/internal/server"
	"pannier.dev/internal/setup"
)

func TestE2EFileSetupRestoreSelfAndDump(t *testing.T) {
	dirA := t.TempDir()
	off := t.TempDir()
	cfg := config.File{
		Engine:      engine.FakeKind,
		DataDir:     dirA,
		SelfInclude: true,
		Schedule:    config.Schedule{Backup: "0 2 * * *", PackCopy: "30 2 * * *", Check: "0 4 * * 0", Maint: "0 5 * * 0"},
		Dumps:       []config.Dump{{Name: "appdb", Kind: "postgres", Command: []string{"echo", "sql"}}},
		Retention:   config.Retention{KeepLast: 1},
		Remotes: []config.Remote{{
			Name:       "off",
			Endpoint:   "file://" + off,
			Bucket:     "bag",
			Prefix:     "cell",
			ObjectLock: true,
			IngestCreds: &config.Creds{
				AccessKey: "ak",
				SecretKey: "sk",
			},
		}},
	}
	p := pipeline.Pipeline{Cfg: cfg, Eng: engine.NewFake()}
	res, err := p.Backup(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	st, err := s3.Open("file://"+off, "bag", "cell")
	if err != nil {
		t.Fatal(err)
	}
	keys, err := st.List(context.Background(), catalog.RelPrefix)
	if err != nil {
		t.Fatal(err)
	}
	if catalog.Newest(keys, "cell") == "" || catalog.Newest(keys, "bags") == "" {
		t.Fatalf("catalog keys %v", keys)
	}

	if err := os.RemoveAll(dirA); err != nil {
		t.Fatal(err)
	}
	dirB := t.TempDir()
	answers := setup.Answers{
		Endpoint:       "file://" + off,
		Bucket:         "bag",
		Prefix:         "cell",
		AccessKey:      "ak",
		SecretKey:      "sk",
		EnginePassword: "vault-pw",
		Surface:        "tty",
		DataDir:        dirB,
	}
	_, err = setup.Run(context.Background(), &answers, setup.Deps{
		Stdout:  io.Discard,
		Systemd: func() bool { return false },
	})
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := config.Load(filepath.Join(dirB, "pannier.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Schedule.Backup != "0 2 * * *" {
		t.Fatalf("schedule %q", loaded.Schedule.Backup)
	}
	bags := pipeline.LoadBags(dirB)
	if len(bags) == 0 || bags[0].ID != res.ID {
		t.Fatalf("bags %+v want %s", bags, res.ID)
	}
	var sawSelf, sawDump bool
	for _, it := range bags[0].Contents {
		if it.ID == "self" && it.SnapshotID != "" {
			sawSelf = true
		}
		if it.ID == "appdb" && it.Kind == "db.dump" && it.SnapshotID != "" {
			sawDump = true
		}
	}
	if !sawSelf || !sawDump {
		t.Fatalf("snapshot ids missing: %+v", bags[0].Contents)
	}

	out, err := server.RestoreBag(context.Background(), bags[0], server.RestoreReq{
		BagID: bags[0].ID, Items: []string{"self", "appdb"}, DumpMode: "new",
	}, engine.NewFake(), loaded.RepoFor(""), dirB)
	if err != nil {
		t.Fatal(err)
	}
	if !out.OK {
		t.Fatalf("restore %+v", out)
	}
	for _, name := range []string{"self", "appdb"} {
		marker := filepath.Join(dirB, "restore", bags[0].ID, name, "RESTORED")
		if _, err := os.Stat(marker); err != nil {
			t.Fatalf("%s: %v", marker, err)
		}
	}

	t.Run("missing catalog", func(t *testing.T) {
		empty := t.TempDir()
		data := t.TempDir()
		st, err := s3.Open("file://"+empty, "bag", "cell")
		if err != nil {
			t.Fatal(err)
		}
		if err := st.Put(context.Background(), "p-demo", strings.NewReader("pack"), 4); err != nil {
			t.Fatal(err)
		}
		a := answers
		a.Endpoint = "file://" + empty
		a.DataDir = data
		_, err = setup.Run(context.Background(), &a, setup.Deps{})
		if err == nil || !strings.Contains(err.Error(), "catalog-aware") {
			t.Fatalf("want catalog-aware, got %v", err)
		}
	})

	t.Run("missing kopia", func(t *testing.T) {
		data := t.TempDir()
		koff := t.TempDir()
		kst, err := s3.Open("file://"+koff, "bag", "cell")
		if err != nil {
			t.Fatal(err)
		}
		kcfg := config.File{
			Engine:   engine.Kopia,
			DataDir:  "/old",
			Schedule: config.Schedule{Backup: "0 2 * * *"},
			Remotes: []config.Remote{{
				Name:       "off",
				Endpoint:   "file://" + koff,
				Bucket:     "bag",
				Prefix:     "cell",
				ObjectLock: true,
				IngestCreds: &config.Creds{
					AccessKeyFile: "/old/ingest.access",
					SecretKeyFile: "/old/ingest.secret",
				},
			}},
		}
		now := time.Date(2026, 12, 31, 21, 0, 0, 0, time.UTC)
		if _, err := catalog.PutCell(context.Background(), kst, catalog.BuildCell(kcfg, now)); err != nil {
			t.Fatal(err)
		}
		a := answers
		a.Endpoint = "file://" + koff
		a.DataDir = data
		_, err = setup.Run(context.Background(), &a, setup.Deps{
			Stdout: io.Discard,
			LookPath: func(string) (string, error) {
				return "", os.ErrNotExist
			},
		})
		if err == nil || !strings.Contains(err.Error(), "kopia") {
			t.Fatalf("want kopia in error, got %v", err)
		}
	})
}
