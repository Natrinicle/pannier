package s3

import (
	"context"
	"encoding/xml"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestHTTPStoreListPutNoHeadDelete(t *testing.T) {
	store := map[string]string{}
	var methods []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		methods = append(methods, r.Method)
		if r.Header.Get("Authorization") == "" {
			t.Error("missing Authorization")
		}
		switch r.Method {
		case http.MethodGet:
			var b strings.Builder
			b.WriteString(`<?xml version="1.0"?><ListBucketResult>`)
			for k := range store {
				b.WriteString("<Contents><Key>")
				b.WriteString(k)
				b.WriteString("</Key></Contents>")
			}
			b.WriteString(`<IsTruncated>false</IsTruncated></ListBucketResult>`)
			w.Write([]byte(b.String()))
		case http.MethodPut:
			body, _ := io.ReadAll(r.Body)
			key := strings.TrimPrefix(r.URL.Path, "/bag/")
			store[key] = string(body)
			w.WriteHeader(http.StatusOK)
		default:
			t.Errorf("unexpected method %s (no Head/Delete)", r.Method)
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	t.Cleanup(srv.Close)

	st, err := OpenWith(Options{
		Endpoint:  srv.URL,
		Bucket:    "bag",
		Prefix:    "cell/",
		AccessKey: "AKIAEXAMPLE",
		SecretKey: "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY",
		Region:    "us-east-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := st.Put(ctx, "p1", strings.NewReader("ab"), 2); err != nil {
		t.Fatal(err)
	}
	keys, err := st.List(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 1 || keys[0] != "p1" {
		t.Fatalf("keys %v", keys)
	}
	for _, m := range methods {
		if m == http.MethodHead || m == http.MethodDelete {
			t.Fatalf("Locked Packs must not %s", m)
		}
	}
}

func TestHTTPStoreGetVsList(t *testing.T) {
	store := map[string]string{}
	var methods []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		methods = append(methods, r.Method)
		if r.Header.Get("Authorization") == "" {
			t.Error("missing Authorization")
		}
		switch r.Method {
		case http.MethodGet:
			if r.URL.Query().Get("list-type") == "2" {
				var b strings.Builder
				b.WriteString(`<?xml version="1.0"?><ListBucketResult>`)
				for k := range store {
					b.WriteString("<Contents><Key>")
					b.WriteString(k)
					b.WriteString("</Key></Contents>")
				}
				b.WriteString(`<IsTruncated>false</IsTruncated></ListBucketResult>`)
				w.Write([]byte(b.String()))
				return
			}
			key := strings.TrimPrefix(r.URL.Path, "/bag/")
			body, ok := store[key]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Write([]byte(body))
		case http.MethodPut:
			body, _ := io.ReadAll(r.Body)
			key := strings.TrimPrefix(r.URL.Path, "/bag/")
			store[key] = string(body)
			w.WriteHeader(http.StatusOK)
		default:
			t.Errorf("unexpected method %s (no Head/Delete)", r.Method)
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	t.Cleanup(srv.Close)

	st, err := OpenWith(Options{
		Endpoint:  srv.URL,
		Bucket:    "bag",
		Prefix:    "cell/",
		AccessKey: "AKIAEXAMPLE",
		SecretKey: "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY",
		Region:    "us-east-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := st.Put(ctx, "catalog/a.json", strings.NewReader(`{"k":1}`), 7); err != nil {
		t.Fatal(err)
	}
	rc, err := st.Get(ctx, "catalog/a.json")
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(rc)
	_ = rc.Close()
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != `{"k":1}` {
		t.Fatalf("object Get %q", got)
	}
	var list listBucketResult
	if xml.Unmarshal(got, &list) == nil && list.XMLName.Local == "ListBucketResult" {
		t.Fatal("object Get unmarshaled as ListBucketResult")
	}
	keys, err := st.List(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 1 || keys[0] != "catalog/a.json" {
		t.Fatalf("keys %v", keys)
	}
	for _, m := range methods {
		if m == http.MethodHead || m == http.MethodDelete {
			t.Fatalf("Locked Packs must not %s", m)
		}
	}
}

func TestHTTPStoreGetStreamsPastEightMiB(t *testing.T) {
	const n = 9 << 20
	body := strings.Repeat("A", n)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if r.URL.Query().Get("list-type") == "2" {
			w.Write([]byte(`<?xml version="1.0"?><ListBucketResult><IsTruncated>false</IsTruncated></ListBucketResult>`))
			return
		}
		w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)

	st, err := OpenWith(Options{
		Endpoint:  srv.URL,
		Bucket:    "bag",
		Prefix:    "cell/",
		AccessKey: "AKIAEXAMPLE",
		SecretKey: "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY",
		Region:    "us-east-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	rc, err := st.Get(context.Background(), "big")
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(rc)
	_ = rc.Close()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != n {
		t.Fatalf("got %d want %d", len(got), n)
	}
}

func TestOpenWithFileURL(t *testing.T) {
	root := t.TempDir()
	st, err := OpenWith(Options{Endpoint: "file://" + root, Bucket: "bag", Prefix: "cell/"})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Put(context.Background(), "p1", strings.NewReader("ab"), 2); err != nil {
		t.Fatal(err)
	}
}

func TestHTTPStoreClientTimeoutAllowsLargeGet(t *testing.T) {
	st, err := OpenWith(Options{
		Endpoint:  "http://127.0.0.1:1",
		Bucket:    "bag",
		AccessKey: "AKIAEXAMPLE",
		SecretKey: "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY",
	})
	if err != nil {
		t.Fatal(err)
	}
	hs, ok := st.(*HTTPStore)
	if !ok {
		t.Fatalf("type %T", st)
	}
	if hs.client.Timeout != 0 && hs.client.Timeout < 30*time.Minute {
		t.Fatalf("Get/CopyBack must not cap at %v; use context deadlines", hs.client.Timeout)
	}
}
