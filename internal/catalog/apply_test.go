package catalog

import (
	"testing"
	"time"

	"pannier.dev/internal/config"
	"pannier.dev/internal/engine"
)

func TestApplyRemapsThisHostKeepsHostPaths(t *testing.T) {
	src := config.File{
		Engine:  engine.Kopia,
		DataDir: "/old",
		Listen:  "10.0.0.1:3477",
		LocalRepo: config.LocalRepo{
			Path:         "/old/repo",
			PasswordFile: "/old/repository.password",
			KopiaConfig:  "/old/kopia.config",
		},
		Selection: config.Selection{
			BareMetal: true,
			HostPaths: []string{"/var/lib/app"},
		},
		SelfInclude: true,
		Schedule:    config.Schedule{Backup: "0 2 * * *"},
		Remotes: []config.Remote{{
			Name:       "off",
			Endpoint:   "https://s3.example",
			Bucket:     "bag",
			Prefix:     "cell",
			ObjectLock: true,
			IngestCreds: &config.Creds{
				AccessKey: "SECRETVALUE",
				SecretKey: "s",
			},
			MaintenanceCreds: &config.Creds{AccessKey: "steward"},
		}},
	}
	snap := BuildCell(src, time.Date(2026, 12, 31, 21, 0, 0, 0, time.UTC))
	got, err := Apply(snap, ApplyIn{
		DataDir:          "/new",
		PasswordFile:     "/new/repository.password",
		IngestAccessFile: "/new/ingest.access",
		IngestSecretFile: "/new/ingest.secret",
		EngineBinary:     "/usr/bin/kopia",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Engine != engine.Kopia {
		t.Fatalf("engine %s", got.Engine)
	}
	if got.DataDir != "/new" {
		t.Fatalf("dataDir %s", got.DataDir)
	}
	if got.Listen != "127.0.0.1:3477" {
		t.Fatalf("listen %s", got.Listen)
	}
	if got.LocalRepo.Path != "/new/repo" || got.LocalRepo.PasswordFile != "/new/repository.password" || got.LocalRepo.KopiaConfig != "/new/kopia.config" || got.LocalRepo.Binary != "/usr/bin/kopia" {
		t.Fatalf("localRepo %+v", got.LocalRepo)
	}
	if len(got.Selection.HostPaths) != 1 || got.Selection.HostPaths[0] != "/var/lib/app" {
		t.Fatalf("hostPaths %+v", got.Selection.HostPaths)
	}
	if len(got.Remotes) != 1 {
		t.Fatalf("remotes %+v", got.Remotes)
	}
	r := got.Remotes[0]
	if r.Endpoint != "https://s3.example" || r.Bucket != "bag" || r.Prefix != "cell" {
		t.Fatalf("remote %+v", r)
	}
	if !r.MaintenanceCreds.Empty() {
		t.Fatalf("maintenanceCreds leaked %+v", r.MaintenanceCreds)
	}
	if r.IngestCreds == nil || r.IngestCreds.AccessKeyFile != "/new/ingest.access" || r.IngestCreds.SecretKeyFile != "/new/ingest.secret" {
		t.Fatalf("ingest paths %+v", r.IngestCreds)
	}
	if r.IngestCreds.AccessKey != "" || r.IngestCreds.SecretKey != "" {
		t.Fatalf("inline ingest keys must be empty %+v", r.IngestCreds)
	}
}
