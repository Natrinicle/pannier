package s3

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCopyMissingPutsOnlyAbsentNeverDeletes(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	dst := NewFileStore(dir)
	if err := dst.Put(ctx, "keep", strings.NewReader("aaa"), 3); err != nil {
		t.Fatal(err)
	}
	if err := dst.Put(ctx, "extra-dest-only", strings.NewReader("zzz"), 3); err != nil {
		t.Fatal(err)
	}
	src := []Object{
		{Key: "keep", Size: 3},
		{Key: "new", Size: 2},
	}
	open := func(_ context.Context, o Object) (io.Reader, int64, error) {
		if o.Key == "keep" {
			t.Fatal("open called for a key that List already showed; would have been a Head-shaped extra read")
		}
		return strings.NewReader("xx"), 2, nil
	}
	res, err := CopyMissing(ctx, src, open, dst)
	if err != nil {
		t.Fatal(err)
	}
	if res.ListedSrc != 2 || res.ListedDst != 2 || res.Put != 1 || res.Skipped != 1 {
		t.Fatalf("result %+v", res)
	}
	keys, err := dst.List(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	have := map[string]bool{}
	for _, k := range keys {
		have[k] = true
	}
	if !have["keep"] || !have["new"] || !have["extra-dest-only"] {
		t.Fatalf("keys %v: dest-only object must survive (never delete)", keys)
	}
}

func TestFileStoreGetRoundTrip(t *testing.T) {
	ctx := context.Background()
	dst := NewFileStore(t.TempDir())
	if err := dst.Put(ctx, "catalog/x.json", strings.NewReader("hi"), 2); err != nil {
		t.Fatal(err)
	}
	rc, err := dst.Get(ctx, "catalog/x.json")
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(rc)
	_ = rc.Close()
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != "hi" {
		t.Fatalf("got %q", b)
	}
	_, err = dst.Get(ctx, "missing")
	if !os.IsNotExist(err) {
		t.Fatalf("missing Get: %v", err)
	}
}

func TestFileStoreRejectsDotDot(t *testing.T) {
	dst := NewFileStore(t.TempDir())
	err := dst.Put(context.Background(), "../escape", strings.NewReader("x"), 1)
	if err == nil {
		t.Fatal("expected path-traversal reject")
	}
	_, err = dst.Get(context.Background(), "../escape")
	if err == nil {
		t.Fatal("expected Get path-traversal reject")
	}
}

func TestCopyBackSkipsCatalogAndExisting(t *testing.T) {
	ctx := context.Background()
	src := NewFileStore(t.TempDir())
	if err := src.Put(ctx, "p-demo", strings.NewReader("old"), 3); err != nil {
		t.Fatal(err)
	}
	if err := src.Put(ctx, "catalog/x-cell.json", strings.NewReader(`{}`), 2); err != nil {
		t.Fatal(err)
	}
	if err := src.Put(ctx, "p-new", strings.NewReader("pack"), 4); err != nil {
		t.Fatal(err)
	}
	destDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(destDir, "p-demo"), []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := CopyBack(ctx, src, destDir)
	if err != nil {
		t.Fatal(err)
	}
	if res.Put != 1 {
		t.Fatalf("put %+v want 1 (p-new only)", res)
	}
	if _, err := os.Stat(filepath.Join(destDir, "catalog", "x-cell.json")); !os.IsNotExist(err) {
		t.Fatalf("catalog must not land in dest: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(destDir, "p-demo"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "keep" {
		t.Fatalf("existing p-demo overwritten: %s", got)
	}
	got, err = os.ReadFile(filepath.Join(destDir, "p-new"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "pack" {
		t.Fatalf("p-new %s", got)
	}
	res2, err := CopyBack(ctx, src, destDir)
	if err != nil {
		t.Fatal(err)
	}
	if res2.Put != 0 {
		t.Fatalf("second copy put %+v", res2)
	}
	if res2.Skipped == 0 {
		t.Fatalf("second copy must skip p-new: %+v", res2)
	}
}

func TestCopyMissingIgnoresCatalogSourceKeys(t *testing.T) {
	ctx := context.Background()
	dst := NewFileStore(t.TempDir())
	src := []Object{
		{Key: "catalog/sneak", Size: 1},
		{Key: "p-ok", Size: 2},
	}
	open := func(_ context.Context, o Object) (io.Reader, int64, error) {
		if strings.HasPrefix(o.Key, "catalog/") {
			t.Fatal("open called for catalog/ key")
		}
		return strings.NewReader("ok"), 2, nil
	}
	res, err := CopyMissing(ctx, src, open, dst)
	if err != nil {
		t.Fatal(err)
	}
	if res.Put != 1 || res.Skipped != 1 {
		t.Fatalf("result %+v", res)
	}
}

type failOnceGet struct {
	ObjectStore
	fails int
}

func (f *failOnceGet) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	if f.fails > 0 {
		f.fails--
		return nil, os.ErrNotExist
	}
	return f.ObjectStore.Get(ctx, key)
}

func TestCopyBackLeavesTmpOnGetError(t *testing.T) {
	ctx := context.Background()
	inner := NewFileStore(t.TempDir())
	if err := inner.Put(ctx, "p-retry", strings.NewReader("body"), 4); err != nil {
		t.Fatal(err)
	}
	src := &failOnceGet{ObjectStore: inner, fails: 1}
	destDir := t.TempDir()
	if _, err := CopyBack(ctx, src, destDir); err == nil {
		t.Fatal("first CopyBack should fail")
	}
	if _, err := os.Stat(filepath.Join(destDir, "p-retry")); !os.IsNotExist(err) {
		t.Fatal("final dest file must not exist after Get error")
	}
	res, err := CopyBack(ctx, src, destDir)
	if err != nil {
		t.Fatal(err)
	}
	if res.Put != 1 {
		t.Fatalf("retry put %+v", res)
	}
	got, err := os.ReadFile(filepath.Join(destDir, "p-retry"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "body" {
		t.Fatalf("got %q", got)
	}
}

func TestOpenFileURL(t *testing.T) {
	root := t.TempDir()
	st, err := Open("file://"+root, "bag", "cell/")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Put(context.Background(), "p1", strings.NewReader("ab"), 2); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(root, "bag", "cell", "p1"))
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != "ab" {
		t.Fatalf("got %q", b)
	}
}
