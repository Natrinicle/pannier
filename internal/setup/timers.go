package setup

import (
	"fmt"
	"io"
	"os/exec"

	"pannier.dev/internal/config"
)

func InstallTimers(sched config.Schedule, systemdPresent bool, out io.Writer) error {
	if out == nil {
		out = io.Discard
	}
	printCron(sched, out)
	if !systemdPresent {
		fmt.Fprintln(out, "warning: systemd is not present; OpenRC is not installed")
		return nil
	}
	for _, unit := range []string{"pannier-backup.timer", "pannier-packcopy.timer", "pannier-maint.timer"} {
		cmd := exec.Command("systemctl", "--user", "enable", "--now", unit)
		if err := cmd.Run(); err != nil {
			printCron(sched, out)
			fmt.Fprintf(out, "warning: could not enable %s: %v\n", unit, err)
			return nil
		}
	}
	return nil
}

func printCron(sched config.Schedule, out io.Writer) {
	fmt.Fprintf(out, "%s pannierd -run backup\n", cronOrStar(sched.Backup))
	fmt.Fprintf(out, "%s pannierd -run packcopy\n", cronOrStar(sched.PackCopy))
	fmt.Fprintf(out, "%s pannierd -run check\n", cronOrStar(sched.Check))
	fmt.Fprintf(out, "%s pannier-maint\n", cronOrStar(sched.Maint))
}

func cronOrStar(s string) string {
	if s == "" {
		return "# (unset)"
	}
	return s
}
