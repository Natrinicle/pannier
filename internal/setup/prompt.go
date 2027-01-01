package setup

import (
	"bufio"
	"fmt"
	"os"
	"strings"
)

func Prompt(d Deps) (Answers, error) {
	in := d.Stdin
	if in == nil {
		in = os.Stdin
	}
	out := d.Stdout
	if out == nil {
		out = os.Stdout
	}
	r := bufio.NewReader(in)
	ask := func(q string) (string, error) {
		fmt.Fprint(out, q)
		line, err := r.ReadString('\n')
		return strings.TrimSpace(line), err
	}
	var a Answers
	var err error
	if a.Endpoint, err = ask("S3 endpoint (file:// or https://): "); err != nil {
		return a, err
	}
	if a.Bucket, err = ask("Bucket: "); err != nil {
		return a, err
	}
	if a.Prefix, err = ask("Prefix (optional): "); err != nil {
		return a, err
	}
	if a.AccessKey, err = ask("Ingest access key: "); err != nil {
		return a, err
	}
	if a.SecretKey, err = ask("Ingest secret key: "); err != nil {
		return a, err
	}
	if a.EnginePassword, err = ask("Engine password (from vault): "); err != nil {
		return a, err
	}
	fmt.Fprintln(out, "[1] this terminal")
	fmt.Fprintln(out, "[2] web console")
	surf, err := ask("Continue in: ")
	if err != nil {
		return a, err
	}
	switch strings.TrimSpace(surf) {
	case "2", "web":
		a.Surface = "web"
	default:
		a.Surface = "tty"
	}
	return a, nil
}
