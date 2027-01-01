package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"pannier.dev/internal/config"
	"pannier.dev/internal/engine"
	"pannier.dev/internal/pipeline"
	"pannier.dev/internal/server"
	"pannier.dev/internal/setup"
	"pannier.dev/web"
)

func main() {
	listen := flag.String("listen", "127.0.0.1:3477", "loopback listen address")
	cfgPath := flag.String("config", "", "YAML config path")
	dataDir := flag.String("data", "", "state directory (default $HOME/.var/pannier)")
	run := flag.String("run", "", "oneshot job: backup or packcopy, then exit (no HTTP, no token on argv)")
	doSetup := flag.Bool("setup", false, "restore-only first run from a catalog-aware bag")
	flag.Parse()

	dir := *dataDir
	if dir == "" {
		dir = os.Getenv("PANNIER_DATA_DIR")
	}
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".var", "pannier")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		log.Fatal(err)
	}

	path := *cfgPath
	if path == "" {
		path = filepath.Join(dir, "pannier.yaml")
	}
	var cfg config.File
	if *doSetup {
		restored, serve, err := runSetup(dir)
		if err != nil {
			log.Fatal(err)
		}
		if !serve {
			return
		}
		cfg = restored
	} else {
		var err error
		cfg, err = config.Load(path)
		if err != nil {
			if !os.IsNotExist(err) {
				log.Fatal(err)
			}
			cfg = config.Default()
			cfg.DataDir = dir
			if err := config.Write(path, cfg); err != nil {
				log.Fatal(err)
			}
			log.Printf("wrote default config %s (engine=%s)", path, cfg.Engine)
		}
	}
	if cfg.DataDir == "" {
		cfg.DataDir = dir
	}
	if *listen != "127.0.0.1:3477" {
		cfg.Listen = *listen
	}
	if cfg.Listen == "" {
		cfg.Listen = "127.0.0.1:3477"
	}
	if err := cfg.ValidateCell(); err != nil {
		log.Fatalf("cell process: %v", err)
	}

	eng, err := engine.New(cfg.Engine, engine.ExecRunner{})
	if err != nil {
		log.Fatal(err)
	}

	if *run != "" {
		if err := runOneshot(*run, cfg, eng); err != nil {
			log.Fatal(err)
		}
		return
	}

	if err := server.ListenAddr(cfg.Listen); err != nil {
		log.Fatal(err)
	}

	pw, generated, err := server.LoadOrCreatePassword(dir, os.Getenv("PANNIER_PASSWORD"))
	if err != nil {
		log.Fatal(err)
	}
	if generated {
		fmt.Fprintf(os.Stdout, "pannierd: generated console password (also %s/console.password): %s\n", dir, pw)
	}

	srv := &server.Server{
		Cfg:      cfg,
		CfgPath:  path,
		DataDir:  dir,
		Password: pw,
		Eng:      eng,
		Web:      web.FS,
		Bags:     pipeline.LoadBags(dir),
	}
	hs := &http.Server{
		Addr:              cfg.Listen,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.Printf("pannierd loopback %s engine=%s", cfg.Listen, cfg.Engine)
	log.Fatal(hs.ListenAndServe())
}

func runSetup(dir string) (config.File, bool, error) {
	a, err := setup.Prompt(setup.Deps{Stdin: os.Stdin, Stdout: os.Stdout})
	if err != nil {
		return config.File{}, false, err
	}
	a.DataDir = dir
	cfg, err := setup.Run(context.Background(), &a, setup.Deps{Stdin: os.Stdin, Stdout: os.Stdout})
	if err != nil {
		return config.File{}, false, err
	}
	bags := pipeline.LoadBags(dir)
	fmt.Fprintf(os.Stdout, "restored %d bags\n", len(bags))
	kinds := map[string]int{}
	for _, b := range bags {
		for _, it := range b.Contents {
			kinds[it.Kind]++
		}
	}
	for k, n := range kinds {
		fmt.Fprintf(os.Stdout, "  %s: %d\n", k, n)
	}
	if a.Surface != "web" {
		bagID, items, dumpMode, err := setup.PromptRestore(os.Stdin, os.Stdout, bags)
		if err != nil {
			return cfg, false, err
		}
		if bagID != "" {
			eng, err := engine.New(cfg.Engine, engine.ExecRunner{})
			if err != nil {
				return cfg, false, err
			}
			var bag pipeline.Bag
			for _, b := range bags {
				if b.ID == bagID {
					bag = b
					break
				}
			}
			out, err := server.RestoreBag(context.Background(), bag, server.RestoreReq{
				BagID: bagID, Items: items, DumpMode: dumpMode,
			}, eng, cfg.RepoFor(bag.Satchel), dir)
			if err != nil {
				return cfg, false, err
			}
			fmt.Fprintf(os.Stdout, "wrote beside %s restored %s\n", out.Target, strings.Join(out.Restored, ", "))
		}
		return cfg, false, nil
	}
	return cfg, true, nil
}

func runOneshot(kind string, cfg config.File, eng engine.Engine) error {
	ctx := context.Background()
	switch kind {
	case "backup":
		pipe := pipeline.Pipeline{Cfg: cfg, Eng: eng, Logf: log.Printf}
		results, err := pipe.BackupAll(ctx)
		if err != nil {
			return err
		}
		bags := pipeline.LoadBags(cfg.DataDir)
		for i := len(results) - 1; i >= 0; i-- {
			sites := 1
			if len(cfg.Remotes) > 0 {
				sites = 2
			}
			bags = append([]pipeline.Bag{results[i].Bag(cfg.Engine, sites)}, bags...)
		}
		if len(bags) > 50 {
			bags = bags[:50]
		}
		return pipeline.SaveBags(cfg.DataDir, bags)
	case "packcopy":
		repo := cfg.Repo()
		for _, rem := range cfg.Remotes {
			dest, err := rem.ObjectDest()
			if err != nil {
				return fmt.Errorf("pack-copy %s creds: %w", rem.Name, err)
			}
			if _, err := eng.PackCopy(ctx, engine.PackCopyIn{Repo: repo, Dest: dest}); err != nil {
				return fmt.Errorf("pack-copy %s: %w", rem.Name, err)
			}
		}
		return nil
	default:
		return fmt.Errorf("unknown -run %q (want backup or packcopy)", kind)
	}
}
