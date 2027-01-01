package pipeline

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"testing"

	cat "pannier.dev/internal/catalog"
	"pannier.dev/internal/config"
	"pannier.dev/internal/engine"
	objs "pannier.dev/internal/s3"
)

func TestBackupFakeCell(t *testing.T) {
	dir := t.TempDir()
	p := Pipeline{
		Cfg: config.File{
			Engine:      engine.FakeKind,
			DataDir:     dir,
			SelfInclude: true,
			Selection:   config.Selection{},
			Retention:   config.Retention{KeepLast: 3},
		},
		Eng: engine.NewFake(),
	}
	res, err := p.Backup(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.ID == "" || len(res.Contents) == 0 {
		t.Fatalf("bag should record contents: %+v", res)
	}
	if res.Contents[0].ID != "self" || !res.Contents[0].Restorable {
		t.Fatalf("self-include should be restorable: %+v", res.Contents[0])
	}
}

func TestBackupRefusesStewardOnCell(t *testing.T) {
	dir := t.TempDir()
	p := Pipeline{
		Cfg: config.File{
			Engine:  engine.FakeKind,
			DataDir: dir,
			Remotes: []config.Remote{{
				Name:             "off",
				MaintenanceCreds: &config.Creds{AccessKeyFile: "/nope"},
			}},
		},
		Eng: engine.NewFake(),
	}
	if _, err := p.Backup(context.Background()); err == nil {
		t.Fatal("cell with Steward keys must fail")
	}
}

func TestBackupAllHouseOnly(t *testing.T) {
	t.Setenv("DOCKER_HOST", "tcp://127.0.0.1:1")
	dir := t.TempDir()
	fake := engine.NewFake()
	p := Pipeline{
		Cfg: config.File{
			Engine:      engine.FakeKind,
			DataDir:     dir,
			SelfInclude: true,
			LocalRepo:   config.LocalRepo{Path: dir + "/house"},
			Selection:   config.Selection{Docker: true, Containers: []string{"web"}},
			Retention:   config.Retention{KeepLast: 1},
			Satchels: []config.Satchel{{
				Name:      "acme",
				LocalRepo: config.LocalRepo{Path: dir + "/acme"},
				Selection: config.Selection{K8s: true, Namespaces: []string{"acme"}},
			}},
		},
		Eng: fake,
	}
	results, err := p.BackupAll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].Satchel != "house" {
		t.Fatalf("want one house bag, got %+v", results)
	}
	house, err := fake.List(context.Background(), engine.Repo{Path: dir + "/house"})
	if err != nil {
		t.Fatal(err)
	}
	houseHasWeb := false
	for _, s := range house {
		if s.Tags["entry"] == "docker:web" {
			houseHasWeb = true
		}
	}
	if !houseHasWeb {
		t.Fatalf("house snaps %+v", house)
	}
	acme, err := fake.List(context.Background(), engine.Repo{Path: dir + "/acme"})
	if err != nil {
		t.Fatal(err)
	}
	if len(acme) != 0 {
		t.Fatalf("retired tenant dir must stay empty: %+v", acme)
	}
}

func TestBackupNamedContainerAndDump(t *testing.T) {
	t.Setenv("DOCKER_HOST", "tcp://127.0.0.1:1")
	dir := t.TempDir()
	p := Pipeline{
		Cfg: config.File{
			Engine:      engine.FakeKind,
			DataDir:     dir,
			SelfInclude: true,
			Selection: config.Selection{
				Docker:     true,
				Containers: []string{"web"},
			},
			Dumps:     []config.Dump{{Name: "appdb", Command: []string{"true"}}},
			Retention: config.Retention{KeepLast: 1},
		},
		Eng: engine.NewFake(),
	}
	res, err := p.Backup(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]Item{}
	for _, it := range res.Contents {
		by[it.ID] = it
	}
	if !by["appdb"].Restorable || by["appdb"].SnapshotID == "" {
		t.Fatalf("dump %+v", by["appdb"])
	}
	if !by["docker:web"].Restorable || by["docker:web"].SnapshotID == "" {
		t.Fatalf("container %+v contents=%+v", by["docker:web"], res.Contents)
	}
}

func TestBackupPutsCatalogAfterOffside(t *testing.T) {
	dir := t.TempDir()
	off := t.TempDir()
	old := []Bag{{ID: "bag-old", Contents: []Item{}}}
	if err := SaveBags(dir, old); err != nil {
		t.Fatal(err)
	}
	p := Pipeline{
		Cfg: config.File{
			Engine:      engine.FakeKind,
			DataDir:     dir,
			SelfInclude: true,
			Schedule:    config.Schedule{Backup: "0 2 * * *"},
			Retention:   config.Retention{KeepLast: 1},
			Remotes: []config.Remote{{
				Name:       "off",
				Endpoint:   "file://" + off,
				Bucket:     "bag",
				Prefix:     "cell",
				ObjectLock: true,
				IngestCreds: &config.Creds{
					AccessKey: "SECRETVALUE",
					SecretKey: "s",
				},
			}},
		},
		Eng: engine.NewFake(),
	}
	res, err := p.Backup(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	st, err := objs.Open("file://"+off, "bag", "cell")
	if err != nil {
		t.Fatal(err)
	}
	keys, err := st.List(context.Background(), "catalog/")
	if err != nil {
		t.Fatal(err)
	}
	var cellKey, bagsKey string
	for _, k := range keys {
		if strings.HasSuffix(k, "-cell.json") {
			cellKey = k
		}
		if strings.HasSuffix(k, "-bags.json") {
			bagsKey = k
		}
	}
	if cellKey == "" || bagsKey == "" {
		t.Fatalf("catalog keys %v", keys)
	}
	rc, err := st.Get(context.Background(), cellKey)
	if err != nil {
		t.Fatal(err)
	}
	cellBody, err := io.ReadAll(rc)
	_ = rc.Close()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(cellBody), `"0 2 * * *"`) {
		t.Fatalf("schedule missing: %s", cellBody)
	}
	if strings.Contains(string(cellBody), "SECRETVALUE") {
		t.Fatal("inline secret leaked into catalog")
	}
	rc, err = st.Get(context.Background(), bagsKey)
	if err != nil {
		t.Fatal(err)
	}
	bagsBody, err := io.ReadAll(rc)
	_ = rc.Close()
	if err != nil {
		t.Fatal(err)
	}
	idx, err := cat.DecodeBags(bagsBody)
	if err != nil {
		t.Fatal(err)
	}
	if len(idx.Bags) != 2 {
		t.Fatalf("want 2 bags, got %+v", idx.Bags)
	}
	if idx.Bags[0].ID != res.ID || idx.Bags[1].ID != "bag-old" {
		t.Fatalf("order %+v want %s then bag-old", idx.Bags, res.ID)
	}
	if len(idx.Bags[0].Contents) == 0 || idx.Bags[0].Contents[0].Kind != "pannier.self" {
		t.Fatalf("contents %+v", idx.Bags[0].Contents)
	}
}

func TestBackupCatalogPutFailureFailsRun(t *testing.T) {
	dir := t.TempDir()
	p := Pipeline{
		Cfg: config.File{
			Engine:      engine.FakeKind,
			DataDir:     dir,
			SelfInclude: true,
			Retention:   config.Retention{KeepLast: 1},
			Remotes: []config.Remote{{
				Name:        "off",
				Endpoint:    "file://" + t.TempDir(),
				Bucket:      "bag",
				ObjectLock:  true,
				IngestCreds: &config.Creds{AccessKey: "a", SecretKey: "b"},
			}},
		},
		Eng: engine.NewFake(),
		OpenStore: func(config.Remote) (objs.ObjectStore, error) {
			return denyStore{}, nil
		},
	}
	_, err := p.Backup(context.Background())
	if err == nil || !strings.Contains(err.Error(), "denied") {
		t.Fatalf("want denied, got %v", err)
	}
}

type denyStore struct{}

func (denyStore) List(context.Context, string) ([]string, error) { return nil, nil }
func (denyStore) Put(context.Context, string, io.Reader, int64) error {
	return errors.New("denied")
}
func (denyStore) Get(context.Context, string) (io.ReadCloser, error) {
	return nil, os.ErrNotExist
}
