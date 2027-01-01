package web

import (
	"bytes"
	"testing"
)

func TestWebSendsDumpMode(t *testing.T) {
	html, err := FS.ReadFile("index.html")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(html, []byte(`id="dump-mode-new"`)) {
		t.Fatal(`index.html missing id="dump-mode-new"`)
	}
	js, err := FS.ReadFile("app.js")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(js, []byte(`"dumpMode"`)) {
		t.Fatal(`app.js must send "dumpMode"`)
	}
}
