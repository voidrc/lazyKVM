package main

import (
	"fmt"
	"os"
	"os/exec"

	"github.com/voidrc/lazyKVM/pkg/commands"
	"github.com/voidrc/lazyKVM/pkg/gui"
)

func main() {
	if _, err := exec.LookPath("virsh"); err != nil {
		fmt.Fprintln(os.Stderr, "virsh not found on PATH; install libvirt (libvirt-clients) first")
		os.Exit(1)
	}
	// virsh, virt-install and virt-clone all inherit this; libvirt's own default for non-root is qemu:///session
	if os.Getenv("LIBVIRT_DEFAULT_URI") == "" {
		os.Setenv("LIBVIRT_DEFAULT_URI", "qemu:///system")
	}
	path := ""
	if cfgDir, err := os.UserConfigDir(); err == nil {
		path = cfgDir + "/lazykvm/config.json"
	}
	keys, err := gui.LoadKeys(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, "lazykvm:", err)
		os.Exit(1)
	}
	stopAll, err := gui.Run(commands.New(), keys)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if stopAll {
		commands.New().StopAll(os.Stdout)
	}
}
