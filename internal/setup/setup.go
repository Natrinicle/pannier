package setup

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"pannier.dev/internal/catalog"
	"pannier.dev/internal/config"
	"pannier.dev/internal/engine"
	"pannier.dev/internal/pipeline"
	"pannier.dev/internal/s3"
)

type Answers struct {
	Endpoint, Bucket, Prefix, AccessKey, SecretKey string
	EnginePassword                                 string
	Surface                                        string
	DataDir                                        string
	EngineBinary                                   string
}

type Deps struct {
	Stdin     io.Reader
	Stdout    io.Writer
	LookPath  func(string) (string, error)
	Systemd   func() bool
	OpenStore func(s3.Options) (s3.ObjectStore, error)
	CopyBack  func(ctx context.Context, src s3.ObjectStore, destDir string) (s3.Result, error)
}

func Run(ctx context.Context, a Answers, d Deps) (config.File, error) {
	out := d.Stdout
	if out == nil {
		out = io.Discard
	}
	open := d.OpenStore
	if open == nil {
		open = s3.OpenWith
	}
	st, err := open(s3.Options{
		Endpoint:  a.Endpoint,
		Bucket:    a.Bucket,
		Prefix:    a.Prefix,
		AccessKey: a.AccessKey,
		SecretKey: a.SecretKey,
	})
	if err != nil {
		return config.File{}, err
	}
	keys, err := st.List(ctx, catalog.RelPrefix)
	if err != nil {
		return config.File{}, err
	}
	cellKey := catalog.Newest(keys, "cell")
	if cellKey == "" {
		return config.File{}, fmt.Errorf("not a catalog-aware Pannier bag")
	}
	cellBody, err := readAll(ctx, st, cellKey)
	if err != nil {
		return config.File{}, err
	}
	snap, err := catalog.DecodeCell(cellBody)
	if err != nil {
		return config.File{}, err
	}
	bagsKey := catalog.Newest(keys, "bags")
	var idx catalog.BagsIndex
	if bagsKey != "" {
		bagsBody, err := readAll(ctx, st, bagsKey)
		if err != nil {
			return config.File{}, err
		}
		idx, err = catalog.DecodeBags(bagsBody)
		if err != nil {
			return config.File{}, err
		}
	}
	eng := snap.Engine
	if eng == "" {
		eng = snap.Cell.Engine
	}
	lookPath := d.LookPath
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	bin := a.EngineBinary
	if bin == "" {
		bin = string(eng)
	}
	if eng != engine.FakeKind {
		found, err := lookPath(bin)
		if err != nil {
			return config.File{}, fmt.Errorf("engine %s not on PATH: %w", eng, err)
		}
		bin = found
	} else {
		bin = a.EngineBinary
	}
	offside := snap.Offside
	if offside == "" {
		offside = "lockedPacks"
	}
	if offside == "lockedPacks" && (eng == engine.Restic || eng == engine.Borg) {
		return config.File{}, fmt.Errorf("%s Locked Packs copy-back is not supported; Live Engine Repo is required", eng)
	}
	if err := os.MkdirAll(a.DataDir, 0o700); err != nil {
		return config.File{}, err
	}
	pwFile := filepath.Join(a.DataDir, "repository.password")
	accessFile := filepath.Join(a.DataDir, "ingest.access")
	secretFile := filepath.Join(a.DataDir, "ingest.secret")
	if err := write0600(pwFile, a.EnginePassword); err != nil {
		return config.File{}, err
	}
	if err := write0600(accessFile, a.AccessKey); err != nil {
		return config.File{}, err
	}
	if err := write0600(secretFile, a.SecretKey); err != nil {
		return config.File{}, err
	}
	cfg, err := catalog.Apply(snap, catalog.ApplyIn{
		DataDir:          a.DataDir,
		PasswordFile:     pwFile,
		IngestAccessFile: accessFile,
		IngestSecretFile: secretFile,
		EngineBinary:     bin,
	})
	if err != nil {
		return config.File{}, err
	}
	yamlPath := filepath.Join(a.DataDir, "pannier.yaml")
	if err := config.Write(yamlPath, cfg); err != nil {
		return config.File{}, err
	}
	pipeBags, err := catalogBagsToPipeline(idx.Bags)
	if err != nil {
		return config.File{}, err
	}
	if err := pipeline.SaveBags(a.DataDir, pipeBags); err != nil {
		return config.File{}, err
	}
	if eng == engine.Kopia && offside == "lockedPacks" {
		copyBack := d.CopyBack
		if copyBack == nil {
			copyBack = s3.CopyBack
		}
		if _, err := copyBack(ctx, st, cfg.LocalRepo.Path); err != nil {
			return config.File{}, fmt.Errorf("copy-back packs: %w", err)
		}
	}
	systemd := false
	if d.Systemd != nil {
		systemd = d.Systemd()
	} else {
		_, err := os.Stat("/run/systemd/system")
		systemd = err == nil
	}
	if err := InstallTimers(cfg.Schedule, systemd, out); err != nil {
		return config.File{}, err
	}
	return cfg, nil
}

func readAll(ctx context.Context, st s3.ObjectStore, key string) ([]byte, error) {
	rc, err := st.Get(ctx, key)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(rc)
}

func write0600(path, body string) error {
	if !strings.HasSuffix(body, "\n") {
		body += "\n"
	}
	return os.WriteFile(path, []byte(body), 0o600)
}

func catalogBagsToPipeline(in []catalog.Bag) ([]pipeline.Bag, error) {
	if in == nil {
		return []pipeline.Bag{}, nil
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	var out []pipeline.Bag
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}
