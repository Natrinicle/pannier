package catalog

import (
	"time"

	"pannier.dev/internal/config"
	"pannier.dev/internal/engine"
)

const (
	RelPrefix = "catalog/"
	KindCell  = "pannier.catalog.cell"
	KindBags  = "pannier.catalog.bags"
	Schema    = 1
)

// Item matches pipeline.Item JSON so the bags index lists the same parcels.
type Item struct {
	ID         string   `json:"id"`
	Kind       string   `json:"kind"`
	Name       string   `json:"name"`
	SnapshotID string   `json:"snapshotId,omitempty"`
	Restorable bool     `json:"restorable"`
	Sequence   bool     `json:"sequence,omitempty"`
	Note       string   `json:"note,omitempty"`
	Paths      []string `json:"paths,omitempty"`
}

// Bag matches pipeline.Bag JSON. catalog must not import pipeline (cycle).
type Bag struct {
	ID       string `json:"id"`
	Started  string `json:"started"`
	Contents []Item `json:"contents"`
	Engine   string `json:"engine,omitempty"`
	Sites    int    `json:"sites"`
	Parcels  int    `json:"parcels"`
	Satchel  string `json:"satchel,omitempty"`
	Node     string `json:"node,omitempty"`
}

type CellSnapshot struct {
	Kind         string           `json:"kind"`
	Schema       int              `json:"schema"`
	FiledAt      time.Time        `json:"filedAt"`
	Engine       engine.Kind      `json:"engine"`
	Offside      string           `json:"offside"`
	Endpoint     string           `json:"endpoint"`
	Bucket       string           `json:"bucket"`
	Prefix       string           `json:"prefix"`
	Schedule     config.Schedule  `json:"schedule"`
	Selection    config.Selection `json:"selection"`
	Dumps        []config.Dump    `json:"dumps"`
	RestoreOrder []string         `json:"restoreOrder"`
	Cell         config.File      `json:"cell"`
}

type BagsIndex struct {
	Kind    string    `json:"kind"`
	Schema  int       `json:"schema"`
	FiledAt time.Time `json:"filedAt"`
	Bags    []Bag     `json:"bags"`
}

func DefaultRestoreOrder() []string {
	return []string{
		"pannier.self",
		"k8s.etcd",
		"k8s.controlplane",
		"host.path",
		"lxc.instance",
		"docker.container",
		"db.dump",
		"k8s.pvc",
	}
}

func BuildCell(cfg config.File, now time.Time) CellSnapshot {
	config.NormalizeFile(&cfg)
	redacted := config.Redact(cfg)
	snap := CellSnapshot{
		Kind:         KindCell,
		Schema:       Schema,
		FiledAt:      now.UTC(),
		Engine:       redacted.Engine,
		Offside:      "lockedPacks",
		Schedule:     redacted.Schedule,
		Selection:    redacted.Selection,
		Dumps:        redacted.Dumps,
		RestoreOrder: DefaultRestoreOrder(),
		Cell:         redacted,
	}
	if len(redacted.Remotes) > 0 {
		r := redacted.Remotes[0]
		snap.Endpoint = r.Endpoint
		snap.Bucket = r.Bucket
		snap.Prefix = r.Prefix
		if r.LiveRepo && !r.ObjectLock {
			snap.Offside = "liveRepo"
		} else {
			snap.Offside = "lockedPacks"
		}
	}
	return snap
}

func BuildBags(bags []Bag, now time.Time) BagsIndex {
	if bags == nil {
		bags = []Bag{}
	}
	return BagsIndex{
		Kind:    KindBags,
		Schema:  Schema,
		FiledAt: now.UTC(),
		Bags:    bags,
	}
}
