package setup

import (
	"bufio"
	"fmt"
	"io"
	"strings"

	"pannier.dev/internal/pipeline"
)

func PickDumpMode(kind, mode string) (string, error) {
	if kind != "db.dump" {
		return "", nil
	}
	switch mode {
	case "overwrite", "new":
		return mode, nil
	default:
		return "", fmt.Errorf("dumpMode required: overwrite or new")
	}
}

func PickDumpModeTTY(r io.Reader, w io.Writer, name string) (string, error) {
	br := bufio.NewReader(r)
	fmt.Fprintf(w, "%s: overwrite existing instance, or new volume and disk?\n", name)
	for {
		fmt.Fprint(w, "dumpMode (overwrite|new): ")
		line, err := br.ReadString('\n')
		if err != nil && len(strings.TrimSpace(line)) == 0 {
			return "", err
		}
		mode := strings.TrimSpace(line)
		got, perr := PickDumpMode("db.dump", mode)
		if perr == nil {
			return got, nil
		}
		fmt.Fprintln(w, perr.Error())
		if err != nil {
			return "", err
		}
	}
}

func PromptRestore(r io.Reader, w io.Writer, bags []pipeline.Bag) (bagID string, items []string, dumpMode string, err error) {
	if len(bags) == 0 {
		fmt.Fprintln(w, "no bags to restore")
		return "", nil, "", nil
	}
	for _, b := range bags {
		fmt.Fprintf(w, "bag %s\n", b.ID)
		for _, it := range b.Contents {
			fmt.Fprintf(w, "  %s (%s)\n", it.ID, it.Kind)
		}
	}
	fmt.Fprint(w, "item ids (space-separated), Enter runs: ")
	br := bufio.NewReader(r)
	line, err := br.ReadString('\n')
	if err != nil && strings.TrimSpace(line) == "" {
		if err == io.EOF {
			return "", nil, "", nil
		}
		return "", nil, "", err
	}
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return "", nil, "", nil
	}
	bag := bags[0]
	if len(bags) > 1 {
		for _, b := range bags {
			if b.ID == fields[0] {
				bag = b
				fields = fields[1:]
				break
			}
		}
	}
	items = fields
	if len(items) == 0 {
		items = []string{"all"}
	}
	needDump := false
	dumpName := ""
	wantAll := len(items) == 1 && items[0] == "all"
	want := map[string]bool{}
	for _, id := range items {
		want[id] = true
	}
	for _, it := range bag.Contents {
		if !wantAll && !want[it.ID] {
			continue
		}
		if it.Kind == "db.dump" {
			needDump = true
			dumpName = it.ID
			break
		}
	}
	if needDump {
		dumpMode, err = PickDumpModeTTY(br, w, dumpName)
		if err != nil {
			return "", nil, "", err
		}
	}
	return bag.ID, items, dumpMode, nil
}
