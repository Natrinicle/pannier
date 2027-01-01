package pipeline

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"pannier.dev/internal/engine"
	"pannier.dev/internal/source"
)

// Relative artifacts in ControlPlanePlan argv. ExecRunner has no Dir,
// so these become absolute paths under $DATADIR/capture/<run>/<kind>/.
var captureRelFiles = map[string]struct{}{
	"snapshot.db":        {},
	"etc-kubernetes.tar": {},
	"etc-etcd.tar":       {},
	"kubelet-config.tar": {},
}

func (p *Pipeline) captureControlPlane(ctx context.Context, repo engine.Repo) ([]engine.Snapshot, []error) {
	var snaps []engine.Snapshot
	var errs []error
	for _, plan := range source.ControlPlanePlan() {
		s, err := p.capturePlan(ctx, repo, plan)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", plan.Kind, err))
			p.log("control-plane %s failed (entry only): %v", plan.Kind, err)
			continue
		}
		snaps = append(snaps, s)
	}
	return snaps, errs
}

func (p *Pipeline) capturePlan(ctx context.Context, repo engine.Repo, plan source.CapturePlan) (engine.Snapshot, error) {
	staging := p.captureDir(plan.Kind)
	if err := os.MkdirAll(staging, 0o700); err != nil {
		return engine.Snapshot{}, err
	}
	for _, step := range plan.Steps {
		argv, skip, err := p.rewriteStep(staging, step)
		if skip {
			if err != nil {
				p.log("%s %s: %v", plan.Kind, step.Name, err)
			}
			continue
		}
		stdout, err := p.runCmd(ctx, step.Env, argv)
		if err != nil {
			if step.Optional || step.Name == "etcdutl-snapshot-status" {
				p.log("%s %s: %v", plan.Kind, step.Name, err)
				continue
			}
			p.log("%s %s: %v", plan.Kind, step.Name, err)
			continue
		}
		if step.Name == "kubeadm-config-export" && len(stdout) > 0 {
			path := filepath.Join(staging, "kubeadm-config.yaml")
			if werr := os.WriteFile(path, stdout, 0o600); werr != nil {
				p.log("%s %s write: %v", plan.Kind, step.Name, werr)
			}
		}
	}
	entries, err := os.ReadDir(staging)
	if err != nil {
		return engine.Snapshot{}, err
	}
	if len(entries) == 0 {
		return engine.Snapshot{}, fmt.Errorf("nothing captured on this node")
	}
	return p.Eng.Snapshot(ctx, engine.SnapshotIn{
		Repo:  repo,
		Paths: []string{staging},
		Tags:  p.tags(plan.Kind, captureEntry(plan.Kind)),
		Host:  hostname(),
	})
}

func captureEntry(kind string) string {
	switch kind {
	case source.KindK8sEtcd:
		return "etcd"
	case source.KindK8sControlPlane:
		return "controlplane"
	default:
		return kind
	}
}

func (p *Pipeline) captureDir(kind string) string {
	run := p.runID
	if run == "" {
		run = "adhoc"
	}
	return filepath.Join(p.dataDir(), "capture", run, kind)
}

func (p *Pipeline) rewriteStep(staging string, cmd source.Command) (argv []string, skip bool, err error) {
	if len(cmd.Argv) == 0 {
		return nil, true, fmt.Errorf("empty argv")
	}
	if _, err := p.lookPath(cmd.Argv[0]); err != nil {
		if cmd.Optional {
			return nil, true, nil
		}
		return nil, true, fmt.Errorf("%s: %w", cmd.Argv[0], err)
	}
	argv = append([]string(nil), cmd.Argv...)
	for i, a := range argv {
		if _, ok := captureRelFiles[a]; ok {
			argv[i] = filepath.Join(staging, a)
		}
	}
	if isTar(argv) {
		return p.filterTar(argv, cmd.Optional)
	}
	if missing := p.missingFlagFiles(argv); len(missing) > 0 {
		if cmd.Optional {
			return nil, true, nil
		}
		return nil, true, fmt.Errorf("missing %s", strings.Join(missing, ", "))
	}
	if cmd.Name == "etcdutl-snapshot-status" {
		db := filepath.Join(staging, "snapshot.db")
		if !p.exists(db) {
			return nil, true, fmt.Errorf("snapshot.db not captured")
		}
	}
	return argv, false, nil
}

func isTar(argv []string) bool {
	return len(argv) > 0 && filepath.Base(argv[0]) == "tar"
}

func (p *Pipeline) filterTar(argv []string, optional bool) ([]string, bool, error) {
	destIdx := -1
	appendMode := false
	for i, a := range argv {
		if a == "-cf" || a == "-rf" || a == "-uf" {
			if i+1 < len(argv) {
				destIdx = i + 1
			}
			appendMode = a == "-rf" || a == "-uf"
			break
		}
	}
	if destIdx < 0 {
		return argv, false, nil
	}
	if appendMode && !p.exists(argv[destIdx]) {
		return nil, true, nil
	}
	out := append([]string(nil), argv[:destIdx+1]...)
	kept := 0
	for _, src := range argv[destIdx+1:] {
		if p.exists(src) {
			out = append(out, src)
			kept++
		}
	}
	if kept == 0 {
		if optional {
			return nil, true, nil
		}
		return nil, true, fmt.Errorf("tar: no existing sources")
	}
	return out, false, nil
}

func (p *Pipeline) missingFlagFiles(argv []string) []string {
	keys := []string{"--cacert", "--cert", "--key", "--kubeconfig"}
	var missing []string
	for i := 0; i < len(argv); i++ {
		a := argv[i]
		for _, k := range keys {
			path := ""
			if a == k && i+1 < len(argv) {
				path = argv[i+1]
				i++
			} else if strings.HasPrefix(a, k+"=") {
				path = strings.TrimPrefix(a, k+"=")
			}
			if path == "" {
				continue
			}
			if !p.exists(path) {
				missing = append(missing, path)
			}
		}
	}
	return missing
}

func (p *Pipeline) lookPath(file string) (string, error) {
	if p.LookPath != nil {
		return p.LookPath(file)
	}
	return exec.LookPath(file)
}

func (p *Pipeline) runCmd(ctx context.Context, env []string, argv []string) ([]byte, error) {
	if len(argv) == 0 {
		return nil, fmt.Errorf("empty argv")
	}
	if p.RunCmd != nil {
		return p.RunCmd(ctx, env, argv)
	}
	return engine.ExecRunner{}.Run(ctx, nil, env, argv...)
}

func (p *Pipeline) exists(path string) bool {
	if p.Exists != nil {
		return p.Exists(path)
	}
	_, err := os.Stat(path)
	return err == nil
}
