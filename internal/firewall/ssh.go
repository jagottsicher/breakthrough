package firewall

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// procDir is swappable so a test never depends on its own real ancestors.
var procDir = "/proc"

// RunningOverSSH reports whether this breakthrough process is itself
// running inside an active SSH session — SSH_CONNECTION or SSH_TTY set,
// the same two variables `man ssh` documents sshd itself exporting into
// every session it starts. The Firewall screen's
// own Add-rule form (see IsSSHRelevant's own doc comment) only arms its
// self-lockout rollback when this is true: an SSH-relevant rule applied
// from a real, local console can never lock anyone out of an SSH
// session that was never there to begin with, so arming a rollback
// for it would just be unexplained, surprising behavior a local
// admin never asked for.
func RunningOverSSH() bool {
	connection, tty := sshEnv()
	return connection != "" || tty != ""
}

// sshPorts is every port the current SSH session may depend on: the usual
// 22, and the one sshd actually accepted this session on — SSH_CONNECTION's
// own fourth field ("client-ip client-port server-ip server-port").
func sshPorts() []int {
	ports := []int{22}
	connection, _ := sshEnv()
	if fields := strings.Fields(connection); len(fields) == 4 {
		if port, err := strconv.Atoi(fields[3]); err == nil && port != 22 {
			ports = append(ports, port)
		}
	}
	return ports
}

// sshEnv returns SSH_CONNECTION and SSH_TTY. sudo removes both by default,
// so under "sudo breakthrough" they are looked up in the environment of
// the processes sudo was started from instead.
func sshEnv() (connection, tty string) {
	connection, tty = os.Getenv("SSH_CONNECTION"), os.Getenv("SSH_TTY")
	if connection != "" || tty != "" || os.Getenv("SUDO_USER") == "" {
		return connection, tty
	}
	for pid := os.Getppid(); pid > 1; pid = parentPID(pid) {
		environ, err := os.ReadFile(fmt.Sprintf("%s/%d/environ", procDir, pid))
		if err != nil {
			continue
		}
		for _, entry := range strings.Split(string(environ), "\x00") {
			if v, ok := strings.CutPrefix(entry, "SSH_CONNECTION="); ok {
				connection = v
			}
			if v, ok := strings.CutPrefix(entry, "SSH_TTY="); ok {
				tty = v
			}
		}
		if connection != "" || tty != "" {
			break
		}
	}
	return connection, tty
}

// parentPID reads pid's own parent out of /proc, 0 if that isn't possible.
func parentPID(pid int) int {
	status, err := os.ReadFile(fmt.Sprintf("%s/%d/status", procDir, pid))
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(status), "\n") {
		if v, ok := strings.CutPrefix(line, "PPid:"); ok {
			parent, _ := strconv.Atoi(strings.TrimSpace(v))
			return parent
		}
	}
	return 0
}
