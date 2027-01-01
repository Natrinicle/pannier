package setup

import (
	"bytes"
	"strings"
	"testing"
)

func TestPickDumpModeTTY(t *testing.T) {
	var out bytes.Buffer
	mode, err := PickDumpModeTTY(strings.NewReader("new\n"), &out, "appdb")
	if err != nil {
		t.Fatal(err)
	}
	if mode != "new" {
		t.Fatalf("mode %q", mode)
	}
	if !strings.Contains(out.String(), "new volume and disk") {
		t.Fatalf("want new volume and disk in %q", out.String())
	}

	out.Reset()
	mode, err = PickDumpModeTTY(strings.NewReader("live\noverwrite\n"), &out, "appdb")
	if err != nil {
		t.Fatal(err)
	}
	if mode != "overwrite" {
		t.Fatalf("after invalid live, mode %q", mode)
	}
}
