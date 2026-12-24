package desktop

import "os/exec"

// onItsOwn: on Windows a started program goes on by itself.
func onItsOwn(*exec.Cmd) {}

// keepOpenFiles: on Windows nothing is handed down unless asked for.
func keepOpenFiles() {}
