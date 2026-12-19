# Manual test checklist

Run with `./lazykvm` (connects to `qemu:///system`). Tick items as you verify them.
Items marked (ISO) need a real installer ISO in `~/KVM/iso/` and an installed guest OS.

## Setup
- [x] `./setup.sh` installs packages and creates `~/KVM/{iso,images,snaps,exports,nets}` on a fresh Arch machine
- [x] `go build -o lazykvm .` and `go test ./...` succeed
- [ ] Starting without `virsh` on PATH prints an error and exits

## Global
- [x] Empty VM list: no key crashes the app
- [x] `tab` / `shift-tab` / `h` / `l` / arrows switch panels; `j` / `k` / arrows move the selection
- [ ] Lists refresh on their own within ~3 seconds after a change made with plain `virsh`
- [ ] `R` refreshes immediately
- [x] `?` shows the keybinding help; `esc` closes it
- [ ] Key hints at the bottom stay fully visible when the window is resized narrower
- [ ] `PgUp` / `PgDn` scroll the details pane
- [x] `q` and `Ctrl-C` quit and leave the terminal clean

## Daemon and init
- [ ] `I` creates the `~/KVM` folders and the `kvm-iso`, `kvm-images`, `kvm-snaps`, `kvm-exports` pools (active, autostart)
- [ ] With the daemon stopped (`sudo systemctl stop libvirtd.service libvirtd.socket`), the details pane shows the connection error
- [ ] `D` starts the daemon from that state and the lists come back
- [ ] `Q` with VMs running: each VM is shut down, stragglers are forced off after 3 seconds, the daemon stops, the app exits

## VMs
- [x] (ISO) `n` creates a VM through the prompts; each prompt starts with its own default, not the previous answer
- [x] `n` shows menus for vCPUs, memory and storage; arrows + enter pick a value
- [ ] `Custom…` in each of those menus opens a text prompt instead
- [x] ISO menu lists the `.iso` files in `~/KVM/iso`; `Custom path…` opens a text prompt
- [ ] With no ISO in `~/KVM/iso`, the ISO step goes straight to the text prompt
- [x] OS variant menu lists the names virt-install accepts; typing filters the list (e.g. `ubu`), backspace widens it again
- [ ] `Auto-detect from ISO` in the OS menu works with a real installer ISO (ISO)
- [ ] `esc` in any menu cancels VM creation and nothing is created
- [ ] `n` with a bad value (empty name, non-numeric vCPUs/RAM, empty ISO) shows an error and creates nothing
- [ ] `n` with an existing image path instead of a disk size uses that image
- [x] `s` starts a stopped VM; marker turns green
- [ ] (ISO) `S` shuts a booted guest down gracefully; marker turns grey
- [x] `K` asks for confirmation, then forces the VM off
- [ ] (ISO) `r` reboots the guest
- [ ] `p` pauses a running VM (yellow marker) and resumes a paused one
- [ ] `a` toggles autostart; `[auto]` appears and disappears
- [ ] `c` opens the serial console; `Ctrl-]` then enter returns to a correctly drawn TUI
- [ ] `e` opens the XML in `$EDITOR`; saving a change is applied; the TUI redraws
- [x] (ISO) `g` opens virt-viewer on the selected VM
- [ ] `C` clones a stopped VM under the new name
- [ ] `d` with a wrong name typed deletes nothing
- [x] `d` with the right name removes the VM, its disk and its snapshots
- [ ] `[` / `]` switch Info / Stats / XML and each shows real data
- [ ] (ISO) Info shows the guest's IP under "Interface addresses" once it has a DHCP lease

## Snapshots
- [ ] Moving between VMs updates the Snapshots panel
- [ ] `n` creates a snapshot; names that are empty or start with `-` are rejected
- [ ] Details pane shows the snapshot info
- [ ] `v` asks for confirmation, then reverts
- [ ] `d` asks for confirmation, then deletes

## Networks
- [x] `s` starts an inactive network (verified with a spare `lkvm-testnet`)
- [x] `S` stops an active network
- [x] `s` on an already active network shows a note pointing to `S` and changes nothing
- [ ] Details pane shows network info and DHCP leases
- [x] `n` creates a NAT network from a name and a /24 subnet; it shows as active and autostarts
- [ ] `n` with a non-/24 or invalid subnet shows an error and defines nothing
- [ ] A VM attached to the new network gets an address in that subnet

## Pools
- [ ] Pools list shows active/inactive markers
- [ ] Details pane shows pool info and its volumes (an ISO dropped into `~/KVM/iso` appears after a pool refresh)

## Configurable keybindings
Config file: `~/.config/lazykvm/config.json`, for example `{"keybindings": {"start": "x", "refresh": "<c-r>"}}`.
- [ ] No config file: all default keys work
- [ ] Remapped action (`"start": "x"`): `x` starts the VM and the old `s` does nothing
- [ ] Remapped special key (`"refresh": "<c-r>"`): Ctrl-R refreshes
- [ ] Bottom hints and the `?` help show the remapped keys
- [ ] Swapping two keys (`"start": "S", "stop": "s"`) works
- [ ] Arrows, tab / shift-tab and Ctrl-C still work whatever the config says
- [ ] Unknown action name: the app refuses to start and names the action
- [ ] Unreadable key (`"start": "abc"`): the app refuses to start and names the key
- [ ] Two actions on the same key: the app refuses to start and names both
- [ ] Reserved key (`<tab>`, `<enter>`, `<esc>`, arrows, `<c-c>`): the app refuses to start
- [ ] Broken JSON: the app refuses to start and the terminal is left clean
- [ ] The "already active" note on a network names the configured stop key

## Session connection
- [x] Without `LIBVIRT_DEFAULT_URI`, the app shows the system VMs (`qemu:///system`)
- [ ] With `LIBVIRT_DEFAULT_URI=qemu:///session`, the app shows the per-user VMs
