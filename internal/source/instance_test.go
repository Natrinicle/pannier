package source

import (
	"context"
	"testing"

	"pannier.dev/internal/config"
)

func TestPickNamedLXCKeepsMarkers(t *testing.T) {
	got := Pick(context.Background(), config.Selection{
		LXC:      true,
		LXCNames: []string{"mail", "lxc:git"},
	})
	by := map[string]Instance{}
	for _, in := range got {
		if in.Kind != KindLXCInstance {
			t.Fatalf("unexpected kind %+v", in)
		}
		by[in.ID] = in
	}
	if _, ok := by["lxc:mail"]; !ok {
		t.Fatalf("missing mail in %+v", got)
	}
	if by["lxc:git"].Name != "git" {
		t.Fatalf("git %+v", by["lxc:git"])
	}
	for id := range by {
		if id != "lxc:mail" && id != "lxc:git" {
			t.Fatalf("named LXC must not include extra live instance %s", id)
		}
	}
}

func TestPickNamedLXCSkip(t *testing.T) {
	got := Pick(context.Background(), config.Selection{
		LXC:      true,
		LXCNames: []string{"mail", "git"},
		SkipLXC:  []string{"lxc:git"},
	})
	by := map[string]Instance{}
	for _, in := range got {
		by[in.ID] = in
	}
	if _, ok := by["lxc:git"]; ok {
		t.Fatal("skipLxc must drop git")
	}
	if by["lxc:mail"].Name != "mail" {
		t.Fatalf("%+v", got)
	}
}
