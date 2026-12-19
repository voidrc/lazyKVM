# lazyKVM

A lazygit-style terminal UI for managing QEMU/KVM virtual machines, written in Go with [gocui](https://github.com/jesseduffield/gocui). It shells out to `virsh` the way lazygit shells out to git.

## Features

- Four-panel TUI: VMs, Snapshots, Networks, Pools, with live details (info/stats/XML tabs for VMs)
- Auto-refresh every 3 seconds; actions refresh immediately
- VM lifecycle: start, shutdown, force off, reboot, pause/resume, autostart toggle
- Serial console and XML edit in the terminal, graphical viewer via virt-viewer
- Create VMs with virt-install: guided menus for vCPUs, memory, storage, ISO image and OS variant (type to filter), each with a Custom option where applicable; clone with virt-clone
- Snapshots: create, revert, delete
- Networks: create NAT networks with DHCP, start/stop; storage pools: inspection
- Init flow creating the ~/KVM layout and libvirt storage pools
- Daemon control: start libvirtd/virtqemud, or stop all VMs + daemon on exit
- The old bash version remains in this repo as `lazykvm.sh`

## Requirements

Arch Linux (and Arch-based distros such as CachyOS) only for now. Future updates may add support for other distros.

Run the setup script once as your normal user. It installs the packages (`libvirt`, `qemu-desktop`, `virt-install`, `virt-viewer`, `dnsmasq`, `go`), creates `~/KVM/{iso,images,snaps,exports,nets}`, and grants the `libvirt-qemu` user access to `~/KVM` so system VMs can use disks stored there:

```
./setup.sh
```

lazyKVM connects to `qemu:///system` by default. To use another connection, set `LIBVIRT_DEFAULT_URI`, for example `LIBVIRT_DEFAULT_URI=qemu:///session ./lazykvm` for per-user VMs.

## Build & run

```
go build -o lazykvm .
./lazykvm
```

## Keybindings

| Key | Action |
| --- | --- |
| `q` / Ctrl-C | quit |
| `Q` | stop all running VMs and the libvirt daemon, then quit |
| tab / shift-tab, `h`/`l`/←/→ | switch panel |
| `j`/`k`/↓/↑ | move selection |
| `[` / `]` | Info / Stats / XML tabs (VM details) |
| PgUp / PgDn | scroll details |
| `R` | refresh |
| `I` | init ~/KVM layout and storage pools |
| `D` | start the libvirt daemon |
| `?` | keybinding help |

### VMs panel

| Key | Action |
| --- | --- |
| `s` | start |
| `S` | graceful shutdown |
| `K` | force off (confirm) |
| `r` | reboot |
| `p` | pause / resume |
| `a` | toggle autostart |
| `c` | serial console |
| `g` | graphical viewer (virt-viewer) |
| `e` | edit XML |
| `n` | new VM (virt-install) |
| `C` | clone VM (virt-clone) |
| `d` | delete VM and its storage (type name to confirm) |

### Snapshots panel

| Key | Action |
| --- | --- |
| `n` | create snapshot |
| `v` | revert to snapshot (confirm) |
| `d` | delete snapshot (confirm) |

### Networks panel

| Key | Action |
| --- | --- |
| `s` | start |
| `S` | stop |
| `n` | new NAT network with DHCP |

Pools are view-only.

## Default KVM layout

`I` creates `~/KVM/{iso,images,snaps,exports,nets}` and defines dir-backed libvirt pools `kvm-iso`, `kvm-images`, `kvm-snaps`, `kvm-exports` pointing at those directories.

## Configuration

Optional config file: `~/.config/lazykvm/config.json` (more precisely `<os.UserConfigDir()>/lazykvm/config.json`). It only overrides the keys you list; everything else keeps its default. Missing file = all defaults.

```json
{ "keybindings": { "start": "x", "refresh": "<c-r>" } }
```

Key syntax: a single character (`x`, `?`, `H`), or a named key in angle brackets: `<tab>`, `<backtab>`, `<enter>`, `<esc>`, `<space>`, `<pgup>`, `<pgdn>`, `<up>`, `<down>`, `<left>`, `<right>`, `<home>`, `<end>`, or `<c-a>`…`<c-z>` for Ctrl combinations. Names are case-insensitive.

| Action | Default | Description |
| --- | --- | --- |
| `quit` | `q` | quit |
| `stopAll` | `Q` | stop all VMs + daemon, quit |
| `refresh` | `R` | refresh |
| `init` | `I` | init ~/KVM + pools |
| `daemon` | `D` | start libvirt daemon |
| `help` | `?` | help |
| `prevTab` | `[` | previous details tab |
| `nextTab` | `]` | next details tab |
| `scrollUp` | `<pgup>` | scroll details up |
| `scrollDown` | `<pgdn>` | scroll details down |
| `up` | `k` | move up |
| `down` | `j` | move down |
| `prevPanel` | `h` | previous panel |
| `nextPanel` | `l` | next panel |
| `start` | `s` | start (VMs, Networks) |
| `stop` | `S` | stop (VMs, Networks) |
| `forceOff` | `K` | force off (VMs) |
| `reboot` | `r` | reboot (VMs) |
| `pause` | `p` | pause/resume (VMs) |
| `autostart` | `a` | autostart (VMs) |
| `console` | `c` | console (VMs) |
| `viewer` | `g` | viewer (VMs) |
| `edit` | `e` | edit XML (VMs) |
| `new` | `n` | new (VMs, Snapshots, Networks) |
| `clone` | `C` | clone (VMs) |
| `delete` | `d` | delete (VMs, Snapshots) |
| `revert` | `v` | revert (Snapshots) |

Always active and not configurable, so nobody can lock themselves out: arrow keys (move/switch panel), tab / shift-tab (switch panel), Ctrl-C (quit). `<enter>` and `<esc>` are reserved for popups. An invalid config (bad JSON, unknown action, unparseable or colliding key, reserved key) aborts startup with an error message.

## Troubleshooting

**Guest gets no address ("network is not using DHCP")**: a host firewall such as `ufw` blocks DHCP, DNS and forwarding on the libvirt bridge. Allow them for the bridge of the network the VM uses (`virbr0` for `default`; see the network details pane for others):

```
sudo ufw allow in on virbr0 to any port 67 proto udp
sudo ufw allow in on virbr0 to any port 53
sudo ufw route allow in on virbr0
sudo ufw route allow out on virbr0
```
