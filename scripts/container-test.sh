#!/bin/sh
# Runs systemd-test.sh in a container started with systemd, made from what a
# system publishes, then restarts it, checks again, updates to a later package,
# goes back and removes everything. For the 64-bit ARM machines of GitHub, which
# run no virtual machine: vm-test.sh says more, because the kernel here is that
# of this machine.
# The container has all the rights over this machine, for systemd: use one made
# for tests. Needs root, Docker and control groups version 2.
# Usage: scripts/container-test.sh debian-13|almalinux-10|raspberry-pi-os PACKAGE LATER_PACKAGE
set -eu
repository=$(realpath "$(dirname "$0")/..")
package=$(realpath "$2")
later=$(realpath "$3")
name=faraman-system
debian='export DEBIAN_FRONTEND=noninteractive; apt-get update -q; apt-get install -qy --no-install-recommends dbus iproute2 openssl procps python3 systemd-sysv; rm -f /usr/sbin/policy-rc.d'
dir=$(mktemp -d)
stop() {
  code=$?
  [ $code = 0 ] || dmesg | grep 'apparmor="DENIED"' | tail -n 5 || true
  docker rm -f $name > /dev/null 2>&1 || true
  if mountpoint -q "$dir/system"; then umount "$dir/system"; fi
  rm -rf "$dir"
  exit $code
}
trap stop EXIT

echo "== $1"
case "$1" in
  debian-13) base=debian:13 prepare=$debian ;;
  almalinux-10) base=almalinux:10 prepare='dnf -yq install iproute openssl procps-ng python3 systemd' ;;
  raspberry-pi-os)
    base=$name:base
    # The address of the last image, which leads to that of its version.
    url=$(curl -fsSLI --retry 3 -o /dev/null -w '%{url_effective}' https://downloads.raspberrypi.com/raspios_lite_arm64_latest)
    file=${url##*/}
    curl -fsSL --retry 3 --output-dir "$dir" -O "$url" -O "$url.sha256"
    (cd "$dir" && sha256sum --check "$file.sha256" && xz -d -T0 "$file")
    mkdir "$dir/system"
    start=$(partx -g -o START -n 2 "$dir/${file%.xz}")
    mount -o "ro,loop,offset=$((start * 512))" "$dir/${file%.xz}" "$dir/system"
    tar -C "$dir/system" -cf - . | docker import - $base > /dev/null
    umount "$dir/system"
    rm "$dir/${file%.xz}"
    # What a Raspberry Pi does when it starts would change this machine, its disk
    # and its network for example, or wait for disks that are not there.
    prepare="rm -r /etc/systemd/system/*.wants /usr/lib/systemd/system-generators/*; : > /etc/fstab; rm -f /etc/machine-id; systemd-machine-id-setup; $debian"
    ;;
  *) echo "unknown system: $1" >&2; exit 1 ;;
esac
printf 'FROM %s\nRUN %s\n' "$base" "set -e; $prepare" | docker build --quiet --tag $name - > /dev/null

# inside COMMAND... runs a command in the container, as root.
inside() { docker exec -e TEST_MACHINE=yes $name "$@"; }
started() {
  for _ in $(seq 60); do
    # "degraded" when a service has failed, which the test does on purpose.
    case "$(inside systemctl is-system-running 2> /dev/null)" in running | degraded) return ;; esac
    sleep 1
  done
  echo "systemd does not finish to start"
  inside systemctl list-jobs
  inside journalctl --no-pager -n 40
  exit 1
}
try() { inside sh /repository/scripts/systemd-test.sh "$@"; }

# A package comes with that of the other processor, for apt to choose.
install -d "$dir/first" "$dir/later"
case "$package" in
  *.deb) cp "${package%_*}"_*.deb "$dir/first/"; cp "${later%_*}"_*.deb "$dir/later/" ;;
  *) cp "$package" "$dir/first/"; cp "$later" "$dir/later/" ;;
esac
first=/packages/first/${package##*/}
later=/packages/later/${later##*/}
# The rules that AppArmor has here for a path also hold for the same path in the
# container, where they stop the chrony of another system.
if [ -f /etc/apparmor.d/usr.sbin.chronyd ]; then apparmor_parser --remove /etc/apparmor.d/usr.sbin.chronyd || true; fi
# Containers tell systemd what they are with the variable "container", which
# Docker alone leaves out: https://systemd.io/CONTAINER_INTERFACE/
docker run --detach --name $name --privileged --cgroupns private --tmpfs /run --stop-signal SIGRTMIN+3 --env container=docker \
  --volume "$repository:/repository:ro" --volume "$dir:/packages:ro" $name /sbin/init > /dev/null
started
try install "$first"

echo "== restart"
docker restart $name > /dev/null
started
try restarted
try update "$later" "$first"
try remove
