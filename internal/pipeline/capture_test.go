package pipeline

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pannier.dev/internal/config"
	"pannier.dev/internal/engine"
	"pannier.dev/internal/source"
)

func TestBackupControlPlaneMissingTools(t *testing.T) {
	dir := t.TempDir()
	p := Pipeline{
		Cfg: config.File{
			Engine:      engine.FakeKind,
			DataDir:     dir,
			SelfInclude: true,
			Selection:   config.Selection{K8s: true, ControlPlane: true},
			Retention:   config.Retention{KeepLast: 1},
		},
		Eng: engine.NewFake(),
		RunCmd: func(ctx context.Context, env []string, argv []string) ([]byte, error) {
			t.Fatalf("must not exec on a node without kubeadm TLS: %v", argv)
			return nil, nil
		},
	}
	res, err := p.Backup(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]Item{}
	for _, it := range res.Contents {
		by[it.ID] = it
	}
	if !by["etcd"].Sequence || by["etcd"].Restorable {
		t.Fatalf("etcd %+v", by["etcd"])
	}
	if by["etcd"].SnapshotID != "" {
		t.Fatalf("laptop without kubeadm must not snapshot etcd: %+v", by["etcd"])
	}
	if by["controlplane"].SnapshotID != "" {
		t.Fatalf("laptop without kubeadm files must not snapshot controlplane: %+v", by["controlplane"])
	}
}

func TestBackupControlPlaneFixture(t *testing.T) {
	dir := t.TempDir()
	var ran []string
	p := Pipeline{
		Cfg: config.File{
			Engine:      engine.FakeKind,
			DataDir:     dir,
			SelfInclude: true,
			Selection:   config.Selection{K8s: true, ControlPlane: true},
			Retention:   config.Retention{KeepLast: 1},
		},
		Eng: engine.NewFake(),
		LookPath: func(file string) (string, error) {
			return file, nil
		},
		Exists: func(path string) bool {
			return true
		},
		RunCmd: func(ctx context.Context, env []string, argv []string) ([]byte, error) {
			if len(argv) == 0 {
				return nil, fmt.Errorf("empty argv")
			}
			ran = append(ran, argv[0])
			switch filepath.Base(argv[0]) {
			case "etcdctl":
				dest := argv[len(argv)-1]
				if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
					return nil, err
				}
				return nil, os.WriteFile(dest, []byte("fake-etcd-snapshot"), 0o600)
			case "etcdutl":
				return []byte("hash revision"), nil
			case "tar":
				dest := tarDest(argv)
				if dest == "" {
					return nil, fmt.Errorf("tar dest: %v", argv)
				}
				if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
					return nil, err
				}
				return nil, os.WriteFile(dest, []byte("fake-tar"), 0o600)
			case "kubectl":
				return []byte("apiVersion: v1\nkind: ConfigMap\n"), nil
			default:
				return nil, fmt.Errorf("unexpected argv %v", argv)
			}
		},
	}
	res, err := p.Backup(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]Item{}
	for _, it := range res.Contents {
		by[it.ID] = it
	}
	if by["etcd"].SnapshotID == "" || by["etcd"].Restorable {
		t.Fatalf("etcd should be snapshotted and stay a sequence: %+v", by["etcd"])
	}
	if by["controlplane"].SnapshotID == "" || by["controlplane"].Restorable {
		t.Fatalf("controlplane %+v", by["controlplane"])
	}
	joined := strings.Join(ran, " ")
	for _, bin := range []string{"etcdctl", "etcdutl", "tar", "kubectl"} {
		if !strings.Contains(joined, bin) {
			t.Fatalf("missing %s in %v", bin, ran)
		}
	}
	etcdDir := filepath.Join(dir, "capture", res.ID, source.KindK8sEtcd)
	if _, err := os.Stat(filepath.Join(etcdDir, "snapshot.db")); err != nil {
		t.Fatalf("staging snapshot.db: %v", err)
	}
	cpDir := filepath.Join(dir, "capture", res.ID, source.KindK8sControlPlane)
	if _, err := os.Stat(filepath.Join(cpDir, "kubeadm-config.yaml")); err != nil {
		t.Fatalf("staging kubeadm-config: %v", err)
	}
}

func TestCaptureSkipsEtcdctlWithoutTLS(t *testing.T) {
	dir := t.TempDir()
	var ran [][]string
	p := Pipeline{
		Cfg: config.File{
			Engine:    engine.FakeKind,
			DataDir:   dir,
			Selection: config.Selection{K8s: true, ControlPlane: true},
		},
		Eng: engine.NewFake(),
		LookPath: func(file string) (string, error) {
			return file, nil
		},
		Exists: func(path string) bool {
			return false
		},
		RunCmd: func(ctx context.Context, env []string, argv []string) ([]byte, error) {
			ran = append(ran, append([]string(nil), argv...))
			return nil, fmt.Errorf("should not run")
		},
	}
	snaps, errs := p.captureControlPlane(context.Background(), engine.Repo{Path: dir})
	if len(snaps) != 0 {
		t.Fatalf("snaps %+v", snaps)
	}
	if len(errs) == 0 {
		t.Fatal("want row errors when nothing was captured")
	}
	if len(ran) != 0 {
		t.Fatalf("etcdctl must not run without TLS files: %v", ran)
	}
}

func tarDest(argv []string) string {
	for i, a := range argv {
		if (a == "-cf" || a == "-rf" || a == "-uf") && i+1 < len(argv) {
			return argv[i+1]
		}
	}
	return ""
}
