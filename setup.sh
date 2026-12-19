#!/usr/bin/env bash
# Arch Linux setup for lazyKVM: installs packages and creates the ~/KVM layout.
set -euo pipefail

command -v pacman >/dev/null || { echo "setup.sh supports Arch-based distros only (pacman not found)" >&2; exit 1; }
[[ $EUID -ne 0 ]] || { echo "run as your normal user; sudo is used where needed" >&2; exit 1; }

sudo pacman -S --needed libvirt qemu-desktop virt-install virt-viewer dnsmasq go

mkdir -p "$HOME"/KVM/{iso,images,snaps,exports,nets}

# qemu:///system runs VMs as libvirt-qemu, which must reach disks under $HOME
setfacl -m u:libvirt-qemu:x "$HOME"
setfacl -R -m u:libvirt-qemu:rwX "$HOME/KVM"

echo "Done. Build with: go build -o lazykvm . — then press D (start daemon) and I (define pools) inside lazykvm."
