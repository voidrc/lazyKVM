# AGENTS

Go TUI for QEMU/KVM (virsh), lazygit-style, using github.com/jesseduffield/gocui.

## Commands

- Build: `go build -o lazykvm .`
- Vet: `go vet ./...`
- Test: `go test ./...`
- Format check: `gofmt -l .` (must be empty)

## Notes

- `pkg/commands` is the virsh backend; tests use a fake `Runner`, no libvirt needed.
- `pkg/gui` is the TUI. `virsh` is not installed on most dev machines: smoke-test with a fake `virsh` script on PATH inside tmux.
- Do not delete `lazykvm.sh`: it is the legacy bash version, kept for reference.
