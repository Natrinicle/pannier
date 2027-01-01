package catalog

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"pannier.dev/internal/config"
	"pannier.dev/internal/engine"
)

func TestObjectKeyCollision(t *testing.T) {
	ts := time.Date(2026, 12, 31, 21, 0, 0, 0, time.UTC)
	first := "catalog/20261231T210000Z-cell.json"
	got := ObjectKey("cell", ts, []string{first})
	if got != "catalog/20261231T210000Z-2-cell.json" {
		t.Fatalf("second key %q", got)
	}
	if got == first {
		t.Fatal("must not reuse first key")
	}
	third := ObjectKey("cell", ts, []string{first, got})
	if third != "catalog/20261231T210000Z-3-cell.json" {
		t.Fatalf("third key %q", third)
	}
	if third == first || third == got {
		t.Fatal("must not reuse earlier keys")
	}
}

func TestNewestPicksLatestTimestamp(t *testing.T) {
	keys := []string{
		"catalog/20261231T200000Z-cell.json",
		"catalog/20261231T210000Z-2-cell.json",
		"catalog/20261231T210000Z-bags.json",
	}
	got := Newest(keys, "cell")
	if got != "catalog/20261231T210000Z-2-cell.json" {
		t.Fatalf("newest cell %q", got)
	}
}

func TestEncodeCellRedactsInlineSecretsNotPaths(t *testing.T) {
	cfg := config.File{
		Engine: engine.Kopia,
		LocalRepo: config.LocalRepo{
			PasswordFile: "/var/lib/pannier/repository.password",
		},
		Remotes: []config.Remote{{
			Name:       "off",
			Endpoint:   "s3.example.com",
			Bucket:     "example-pannier-packs",
			Prefix:     "cell-a",
			ObjectLock: true,
			IngestCreds: &config.Creds{
				AccessKey:     "SECRETVALUE",
				AccessKeyFile: "/var/lib/pannier/ingest.access",
			},
		}},
		Schedule: config.Schedule{Backup: "0 2 * * *"},
	}
	now := time.Date(2026, 12, 31, 21, 0, 0, 0, time.UTC)
	b, err := EncodeCell(BuildCell(cfg, now))
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if !strings.Contains(s, `"***"`) {
		t.Fatalf("want redacted inline key, got %s", s)
	}
	if !strings.Contains(s, "/var/lib/pannier/ingest.access") {
		t.Fatalf("want access key path, got %s", s)
	}
	if !strings.Contains(s, "/var/lib/pannier/repository.password") {
		t.Fatalf("want password file path, got %s", s)
	}
	if strings.Contains(s, "SECRETVALUE") {
		t.Fatal("inline secret leaked")
	}
	if strings.Contains(s, `"password":`) {
		t.Fatal("must not add a password field")
	}
}

func TestDecodeRoundTripSchema1(t *testing.T) {
	now := time.Date(2026, 12, 31, 21, 0, 0, 0, time.UTC)
	snap := BuildCell(config.File{Engine: engine.Kopia}, now)
	b, err := EncodeCell(snap)
	if err != nil {
		t.Fatal(err)
	}
	got, err := DecodeCell(b)
	if err != nil {
		t.Fatal(err)
	}
	if got.Kind != KindCell || got.Schema != Schema {
		t.Fatalf("cell %+v", got)
	}
	idx := BuildBags([]Bag{{ID: "bag-1", Contents: []Item{{ID: "self", Kind: "pannier.self"}}}}, now)
	bb, err := EncodeBags(idx)
	if err != nil {
		t.Fatal(err)
	}
	gidx, err := DecodeBags(bb)
	if err != nil {
		t.Fatal(err)
	}
	if gidx.Kind != KindBags || gidx.Schema != Schema || len(gidx.Bags) != 1 {
		t.Fatalf("bags %+v", gidx)
	}
	raw := []byte(`{"kind":"pannier.catalog.cell","schema":1,"filedAt":"2026-12-31T21:00:00Z","engine":"kopia","offside":"lockedPacks","restoreOrder":["pannier.self"],"cell":{},"future":true}`)
	extra, err := DecodeCell(raw)
	if err != nil {
		t.Fatal(err)
	}
	if extra.Kind != KindCell || extra.Engine != engine.Kopia {
		t.Fatalf("unknown field decode %+v", extra)
	}
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(raw, &probe); err != nil {
		t.Fatal(err)
	}
	if _, ok := probe["future"]; !ok {
		t.Fatal("fixture missing future")
	}
}

func TestIsCatalogKey(t *testing.T) {
	if !IsCatalogKey("catalog/x") {
		t.Fatal("catalog/x")
	}
	if IsCatalogKey("p/pxxx") {
		t.Fatal("p/pxxx")
	}
	if IsCatalogKey("catalog") {
		t.Fatal("catalog without slash")
	}
}
