#!/bin/sh
# Runs systemd-test.sh in a real virtual machine, made from the official image
# of a system, then restarts that machine, checks again, updates to a later
# package, goes back and removes everything. Unlike a container,
# it has its own kernel, and SELinux where the system enables it.
# Needs KVM, qemu-system-x86, qemu-utils, cloud-image-utils and an SSH client.
# Usage: scripts/vm-test.sh debian-13|almalinux-10 PACKAGE LATER_PACKAGE
set -eu
repository=$(realpath "$(dirname "$0")/..")
package=$(realpath "$2")
later=$(realpath "$3")
case "$1" in
  debian-13)
    url=https://cloud.debian.org/images/cloud/trixie/latest
    image=debian-13-generic-amd64.qcow2 sums=SHA512SUMS check=sha512sum
    ;;
  almalinux-10)
    url=https://repo.almalinux.org/almalinux/10/cloud/x86_64/images
    image=AlmaLinux-10-GenericCloud-latest.x86_64.qcow2 sums=CHECKSUM check=sha256sum
    ;;
  *) echo "unknown system: $1" >&2; exit 1 ;;
esac
dir=$(mktemp -d)
cd "$dir"
stop() {
  code=$?
  [ $code = 0 ] || tail -n 30 console.log 2> /dev/null || true
  [ ! -f vm.pid ] || kill "$(cat vm.pid)" 2> /dev/null || true
  rm -rf "$dir"
  exit $code
}
trap stop EXIT

echo "== image $image"
curl -fsSL --retry 3 -O "$url/$image" -O "$url/$sums"
grep " $image\$" "$sums" | $check --check -
qemu-img resize -q "$image" 10G

echo "== virtual machine"
ssh-keygen -q -t ed25519 -N "" -f key
cat > user-data <<END
#cloud-config
users:
  - name: tester
    shell: /bin/bash
    sudo: "ALL=(ALL) NOPASSWD:ALL"
    ssh_authorized_keys: ["$(cat key.pub)"]
END
cloud-localds seed.img user-data
qemu-system-x86_64 -machine q35,accel=kvm -cpu host -smp 2 -m 2048 -display none -serial file:console.log \
  -drive "file=$image,if=virtio" -drive file=seed.img,format=raw,if=virtio \
  -nic user,model=virtio-net-pci,hostfwd=tcp:127.0.0.1:2222-:22 -daemonize -pidfile vm.pid

# The machine is new, so nobody knows its key yet.
vm() { ssh -q -i key -p 2222 -o BatchMode=yes -o ConnectTimeout=5 -o ServerAliveInterval=5 -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null tester@127.0.0.1 "$@"; }
# Waits for a start of the machine that is not the one given.
started() {
  for _ in $(seq 60); do
    boot=$(vm cat /proc/sys/kernel/random/boot_id) && [ "$boot" != "$1" ] && return
    sleep 3
  done
  echo "the machine does not answer"
  exit 1
}
started none
vm sudo cloud-init status --wait > /dev/null || true
tar -C "$repository" -cf - packaging scripts | vm tar -xf -
# A .deb comes with that of the other processor, for apt to choose.
send() { vm mkdir "$1" && (cd "$(dirname "$2")" && case "$2" in *.deb) tar -cf - "$(basename "${2%_*}")"_*.deb ;; *) tar -cf - "$(basename "$2")" ;; esac) | vm tar -C "$1" -xf -; }
send first "$package"
send later "$later"
first=first/$(basename "$package")
later=later/$(basename "$later")
vm sudo TEST_MACHINE=yes sh scripts/systemd-test.sh install "$first"

echo "== restart"
vm sudo systemctl reboot || true
started "$boot"
vm sudo TEST_MACHINE=yes sh scripts/systemd-test.sh restarted
vm sudo TEST_MACHINE=yes sh scripts/systemd-test.sh update "$later" "$first"
vm sudo TEST_MACHINE=yes sh scripts/systemd-test.sh remove
