#!/bin/sh
# Installs Proxmox VE in virtual machines, with the packages of Proxmox and its
# own guide, and has the module read it. Everything is made up, and nothing is
# left afterwards.
#   host      one host: guests in each state, a token without the rights it needs
#             or with too many, expired or deleted, a host that does not answer,
#             a restart, backups that succeed and one that fails
#   cluster   two hosts, one of which stops, then comes back
# Needs root, KVM, 4 GiB of memory for each host, qemu-system-x86, qemu-utils,
# cloud-image-utils, iptables, curl, Python and an SSH client.
# Usage: scripts/proxmox-test.sh PATH_TO_FARAMAN host|cluster
set -eu
faraman=$(realpath "$1")
case "$2" in
  host) hosts=pve1 ;;
  cluster) hosts="pve1 pve2" ;;
  *) echo "unknown part: $2" >&2; exit 1 ;;
esac
dir=$(mktemp -d)
cd "$dir"
begin=$(date +%s)
step() { echo "== $(($(date +%s) - begin)) s: $*"; }

stop() {
  code=$?
  [ $code = 0 ] || tail -n 30 pve1.console pve2.console install-pve?.log guests.log backups.log agent.log 2> /dev/null || true
  for pid in agent.pid pve1.pid pve2.pid; do [ ! -f $pid ] || kill -KILL "$(cat $pid)" 2> /dev/null || true; done
  sleep 1
  for name in pve1 pve2 pve-lan; do ip link delete $name 2> /dev/null || true; done
  iptables -t nat -D POSTROUTING -s 192.0.2.0/24 ! -d 192.0.2.0/24 -j MASQUERADE 2> /dev/null || true
  for way in -i -o; do iptables -D FORWARD $way pve-lan -j ACCEPT 2> /dev/null || true; done
  echo "$forward" > /proc/sys/net/ipv4/ip_forward
  rm -rf "$dir"
  exit $code
}
forward=$(cat /proc/sys/net/ipv4/ip_forward)
trap stop EXIT

step "$2: machine"
grep -m 1 "model name" /proc/cpuinfo
echo "nested: $(cat /sys/module/kvm_*/parameters/nested 2> /dev/null || echo unknown)"
free -m
df -h / "$dir"

step "network"
ip link add pve-lan type bridge
ip address add 192.0.2.1/24 dev pve-lan
ip link set pve-lan up
echo 1 > /proc/sys/net/ipv4/ip_forward
iptables -t nat -A POSTROUTING -s 192.0.2.0/24 ! -d 192.0.2.0/24 -j MASQUERADE
for way in -i -o; do iptables -I FORWARD $way pve-lan -j ACCEPT; done
# The stub of systemd-resolved only answers the machine itself.
dns=$(awk '$1 == "nameserver" && $2 !~ /^127|:/ { print $2; exit }' /run/systemd/resolve/resolv.conf /etc/resolv.conf 2> /dev/null)

step "image of Debian 13"
url=https://cloud.debian.org/images/cloud/trixie/latest image=debian-13-generic-amd64.qcow2
curl -fsSL --retry 3 -O "$url/$image" -O "$url/SHA512SUMS"
grep " $image\$" SHA512SUMS | sha512sum --check -

ssh-keygen -q -t ed25519 -N "" -f key
# The machines are new, so nobody knows their keys yet.
on() {
  host=$1
  shift
  ssh -q -i key -o BatchMode=yes -o ConnectTimeout=5 -o ServerAliveInterval=5 -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null "root@$(address "$host")" "$@"
}
address() { echo "192.0.2.1${1#pve}"; }

start() {
  # shellcheck disable=SC2094
  qemu-system-x86_64 -name "$1" -machine q35,accel=kvm -cpu host -smp 4 -m 4096 -display none -serial "file:$1.console" \
    -drive "file=$1.qcow2,if=virtio,cache=unsafe,discard=unmap" -drive "file=$1.seed,format=raw,if=virtio,readonly=on" \
    -netdev "tap,id=lan,ifname=$1,script=no,downscript=no" -device "virtio-net-pci,netdev=lan,mac=02:00:5e:00:00:1${1#pve},addr=0x10" \
    -daemonize -pidfile "$1.pid"
}

# Waits for a start of the machine that is not the one given.
started() {
  for _ in $(seq 100); do
    boot=$(on "$1" cat /proc/sys/kernel/random/boot_id) && [ "$boot" != "$2" ] && return
    sleep 2
  done
  echo "$1 does not answer"
  exit 1
}

restart() {
  before=$(on "$1" cat /proc/sys/kernel/random/boot_id)
  on "$1" systemctl reboot || true
  started "$1" "$before"
}

create() {
  qemu-img create -q -f qcow2 -b $image -F qcow2 "$1.qcow2" 20G
  cat > "$1.user" <<END
#cloud-config
hostname: $1
manage_etc_hosts: false
disable_root: false
users:
  - name: root
    ssh_authorized_keys: ["$(cat key.pub)"]
END
  cat > "$1.network" <<END
version: 2
ethernets:
  enp0s16:
    addresses: [$(address "$1")/24]
    routes: [{ to: default, via: 192.0.2.1 }]
    nameservers: { addresses: [$dns] }
END
  cloud-localds -N "$1.network" "$1.seed" "$1.user"
  ip tuntap add "$1" mode tap
  ip link set "$1" master pve-lan up
  start "$1"
}

# https://pve.proxmox.com/wiki/Install_Proxmox_VE_on_Debian_13_Trixie
install_pve() {
  started "$1" none
  step "$1 answers"
  on "$1" cloud-init status --wait > /dev/null || true
  on "$1" sh -eu <<'END'
export DEBIAN_FRONTEND=noninteractive
touch /etc/cloud/cloud-init.disabled
# The packages of Proxmox VE replace grub, which then asks where it must go.
echo "grub-pc grub-pc/install_devices multiselect /dev/vda" | debconf-set-selections
cat > /etc/hosts <<HOSTS
127.0.0.1 localhost
192.0.2.11 pve1.example.org pve1
192.0.2.12 pve2.example.org pve2
HOSTS
curl -fsSL --retry 3 -o /usr/share/keyrings/proxmox-archive-keyring.gpg https://enterprise.proxmox.com/debian/proxmox-archive-keyring-trixie.gpg
echo "136673be77aba35dcce385b28737689ad64fd785a797e57897589aed08db6e45  /usr/share/keyrings/proxmox-archive-keyring.gpg" | sha256sum --check -
cat > /etc/apt/sources.list.d/pve-install-repo.sources <<SOURCES
Types: deb
URIs: http://download.proxmox.com/debian/pve
Suites: trixie
Components: pve-no-subscription
Signed-By: /usr/share/keyrings/proxmox-archive-keyring.gpg
SOURCES
apt-mark hold linux-image-amd64 # the next kernel is that of Proxmox VE
rm -f /var/lib/man-db/auto-update
apt-get update -q
apt-get full-upgrade -qy
apt-get install -qy proxmox-default-kernel
END
  step "$1 has the kernel of Proxmox VE"
  restart "$1"
  step "$1 answers again"
  on "$1" sh -eu -s "$(address "$1")" "$dns" <<'END'
export DEBIAN_FRONTEND=noninteractive
uname -r
echo "postfix postfix/main_mailer_type select Local only" | debconf-set-selections
apt-get install -qy proxmox-ve postfix open-iscsi chrony
apt-get clean
# The network as the installer of Proxmox VE sets it, instead of that of the image.
cat > /etc/network/interfaces <<INTERFACES
auto lo
iface lo inet loopback

iface enp0s16 inet manual

auto vmbr0
iface vmbr0 inet static
    address $1/24
    gateway 192.0.2.1
    bridge-ports enp0s16
    bridge-stp off
    bridge-fd 0
INTERFACES
# The package of ifupdown2 left another one there, which would replace it at the restart.
rm -f /etc/network/interfaces.new /etc/netplan/*.yaml /etc/resolv.conf
echo "nameserver $2" > /etc/resolv.conf
for unit in systemd-networkd.service systemd-networkd.socket systemd-resolved.service; do systemctl disable $unit || true; done
pvesm set local --content images,rootdir,vztmpl,iso,backup,snippets
END
  step "$1 has Proxmox VE"
  restart "$1"
}

step "installation of Proxmox VE"
for host in $hosts; do
  create "$host"
  (
    install_pve "$host" > "install-$host.log" 2>&1
    touch "$host.ready"
  ) &
done
wait
for host in $hosts; do
  [ -e "$host.ready" ] || { echo "$host is not ready"; exit 1; }
  on "$host" 'pveversion; uname -r; systemctl is-active pveproxy pvedaemon pvestatd pve-cluster; systemctl --failed --no-legend; ls -l /dev/kvm; free -m; df -h /'
done
grep -hE "^(== |Fetched)" install-*.log

cat > flat.py <<'END'
"""Writes the answer of the agent as lines: the state, the messages, then each row."""
import json
import sys

document = json.load(sys.stdin)["documents"][0]
print("status=" + document["status"], "version=" + document["service"].get("version", ""))
for message in document.get("messages") or []:
    print("message: " + message["en"])
for view in document.get("views") or []:
    for row in view["rows"]:
        print(view["id"] + ": " + "; ".join(
            c["id"] + "=" + c.get("states", {}).get(cell, {}).get("label", {}).get("en", cell)
            for c, cell in zip(view["columns"], row)))
END

# Reads Proxmox VE with the module until a line matches.
see() {
  from=$(date +%s)
  while [ $(($(date +%s) - from)) -lt 120 ]; do
    if curl -sS --noproxy 127.0.0.1 --cacert pki/ca.crt --cert pki/faraman-interface.crt --key pki/faraman-interface.key https://127.0.0.1:9443/v1/documents > answer.json &&
      python3 flat.py < answer.json > seen.txt && grep -qE -- "$1" seen.txt; then
      echo "after $(($(date +%s) - from)) s: $(grep -E -m 1 -- "$1" seen.txt)"
      return
    fi
    sleep 2
  done
  # The rest is still worth trying.
  echo "not seen: $1"
  cat seen.txt
  failed=yes
  for host in $hosts; do
    echo "-- $host"
    ping -c 1 -W 2 "$(address "$host")" || true
    on "$host" 'systemctl list-jobs; systemctl --failed --no-legend; systemctl status --no-pager pve-guests lxc networking
      systemd-analyze critical-chain --no-pager pve-guests.service; journalctl --no-pager -b -p warning -n 40; journalctl --no-pager -b -u pve-guests
      ip -brief address; pvenode task list; pvecm status; ls -l /etc/corosync /etc/pve/priv; systemctl status --no-pager corosync pve-cluster' 2>&1 || echo "$host refuses SSH"
  done
}
failed=no
ok='^status=ok'

step "guests"
on pve1 sh -eu > guests.log <<'END'
[ -e /dev/kvm ] && kvm="--cpu host" || kvm="--kvm 0 --cpu qemu64"
pveam update
template=$(pveam available --section system | awk '$2 ~ /^alpine-.*_amd64/ { print $2 }' | sort -V | tail -n 1)
pveam download local "$template"
container() { id=$1; shift; pct create "$id" "local:vztmpl/$template" --memory 128 --swap 0 --cores 1 --rootfs local:1 --unprivileged 1 "$@"; }
container 101 --hostname web --onboot 1 --tags "made-up;web" --net0 name=eth0,bridge=vmbr0,hwaddr=02:00:5E:00:01:01,ip=192.0.2.101/24,gw=192.0.2.1,firewall=1
container 102 --hostname files --net0 name=eth0,bridge=vmbr0,hwaddr=02:00:5E:00:01:02,tag=20,ip=dhcp
pct start 101
# They have no system, which could stop when asked to.
machine() { id=$1; shift; qm create "$id" --startup down=2 --memory 128 --cores 1 $kvm --ostype l26 --scsi0 local:1 "$@"; }
machine 201 --name db --net0 virtio=02:00:5E:00:02:01,bridge=vmbr0
machine 202 --name waiting --net0 virtio=02:00:5E:00:02:02,bridge=vmbr0,link_down=1
machine 203 --name base
qm start 201
qm start 202
qm suspend 202
qm template 203
pct list
qm list
END
tail -n 12 guests.log

step "token without rights, as in the guide but before its last commands"
on pve1 pveum user add faraman@pve --comment "'Faraman, read-only'"
on pve1 pveum acl modify / --users faraman@pve --roles PVEAuditor
token() { on pve1 pveum user token add faraman@pve web --privsep 1 --output-format json | python3 -c 'import json, sys; print("faraman@pve!web=" + json.load(sys.stdin)["value"])' > pve-token; }
umask 077
token
on pve1 cat /etc/pve/pve-root-ca.pem > pve-root-ca.pem
"$faraman" pki init -dir pki > /dev/null
"$faraman" pki agent -dir pki -name pve -hosts 127.0.0.1 > /dev/null
"$faraman" pki interface -dir pki > /dev/null
cat > agent.json <<END
{
  "name": "pve", "listen": "127.0.0.1:9443",
  "tls": { "ca": "pki/ca.crt", "cert": "pki/pve.crt", "key": "pki/pve.key" },
  "modules": [ { "id": "pve", "type": "proxmox",
    "settings": { "url": "https://192.0.2.11:8006", "ca_file": "pve-root-ca.pem", "token_file": "pve-token" } } ]
}
END
"$faraman" agent -config agent.json -check || true # it has no right yet
"$faraman" agent -config agent.json 2> agent.log & echo $! > agent.pid
sleep 1
see "^message: The token has no right"

step "token of the guide"
rights() { on pve1 pveum acl "$1" "$2" --tokens "'faraman@pve!web'" --roles "$3"; }
rights modify / PVEAuditor
on pve1 pveum user token permissions faraman@pve web
see "$ok version=9\."
see "^guests: name=web; vmid=101; state=Running"
see "^guests: name=files; vmid=102; state=Stopped"
see "^guests: name=db; vmid=201; state=Running"
see "^guests: name=waiting; vmid=202; state=Paused"
see "^guests: name=base; vmid=203; state=Template"
see "^network: machine=web; .*ip=192\.0\.2\.101"
see "^backups: name=web; vmid=101; state=None known"

step "backups"
on pve1 sh -eu > backups.log 2>&1 <<'END'
vzdump 101 --storage local --mode snapshot
# One task for several guests, which are only named in its log. One of them fails.
qm set 202 --lock backup
if vzdump 102 202 201 --storage local --mode snapshot; then echo "none of them failed"; exit 1; fi
qm unlock 202
END
grep -E "Backup of VM|mode instead|^ERROR" backups.log
see "^backups: name=web; vmid=101; state=Successful; done=20"
see "^backups: name=files; vmid=102; state=Successful; done=20"
see "^backups: name=db; vmid=201; state=Successful; done=20"
see "^backups: name=waiting; vmid=202; state=Last try failed; done=$"
if grep "^backups: name=base" seen.txt; then failed=yes; fi # a template
cat seen.txt

alone() {
  step "token that does not see everything"
  rights delete / PVEAuditor
  rights modify /vms PVEAuditor
  see "^message: The token does not see everything"
  rights delete /vms PVEAuditor

  step "token that can change something"
  on pve1 pveum acl modify / --users faraman@pve --roles PVEVMAdmin
  rights modify / PVEVMAdmin
  see "^message: The token can change Proxmox VE"
  rights delete / PVEVMAdmin
  on pve1 pveum acl delete / --users faraman@pve --roles PVEVMAdmin
  rights modify / PVEAuditor
  see "$ok"

  step "token expired, then valid again"
  on pve1 pveum user token modify faraman@pve web --expire 1
  see "^message: Proxmox VE refuses the token"
  on pve1 pveum user token modify faraman@pve web --expire 0
  see "$ok"

  step "token deleted, then another one"
  on pve1 pveum user token remove faraman@pve web
  see "^message: Proxmox VE refuses the token"
  token
  rights modify / PVEAuditor
  see "$ok"

  step "web service stopped, then started"
  on pve1 systemctl stop pveproxy
  see "^message: The machine answers, but the web service"
  on pve1 systemctl start pveproxy
  see "$ok"

  step "host that does not answer, then answers again"
  kill -STOP "$(cat pve1.pid)"
  see "^message: Proxmox VE does not answer in time"
  kill -CONT "$(cat pve1.pid)"
  see "$ok"

  step "restart of the host"
  restart pve1
  see "$ok"
  see "^guests: name=web; vmid=101; state=Running"
  see "^guests: name=db; vmid=201; state=Stopped"
}

together() {
  step "cluster"
  on pve2 'cat /root/.ssh/id_*.pub' | on pve1 'cat >> /root/.ssh/authorized_keys'
  on pve1 sh -eu <<'END'
pvecm create lab --link0 192.0.2.11
for _ in $(seq 60); do
  if grep '"quorate": 1' /etc/pve/.members; then break; fi
  sleep 1
done
END
  on pve2 sh -eu <<'END'
ssh-keyscan -t ed25519,rsa 192.0.2.11 >> /root/.ssh/known_hosts 2> /dev/null
pvecm add 192.0.2.11 --use_ssh --link0 192.0.2.12
pvecm status
END
  see "^nodes: name=pve2; .*state=Online"
  on pve2 sh -eu > guests.log <<'END'
pveam update
template=$(pveam available --section system | awk '$2 ~ /^alpine-.*_amd64/ { print $2 }' | sort -V | tail -n 1)
pveam download local "$template"
pct create 301 "local:vztmpl/$template" --memory 128 --swap 0 --cores 1 --rootfs local:1 --unprivileged 1 --hostname mail --onboot 1 \
  --net0 name=eth0,bridge=vmbr0,hwaddr=02:00:5E:00:03:01,ip6=2001:db8::301/64
pct start 301
END
  see "^guests: name=mail; vmid=301; state=Running; node=pve2"
  see "$ok"
  cat seen.txt

  echo "::group::answers of the API"
  for path in version access/permissions cluster/resources nodes/pve1/lxc/101/config?current=1 nodes/pve1/qemu/202/config?current=1 nodes/pve2/lxc/301/config?current=1 \
    "nodes/pve1/tasks?typefilter=vzdump"; do
    echo "$path"
    echo "header = \"Authorization: PVEAPIToken=$(cat pve-token)\"" | curl -sS -K - --noproxy 192.0.2.11 --cacert pve-root-ca.pem "https://192.0.2.11:8006/api2/json/$path"
    echo
  done
  echo "::endgroup::"

  step "one host of the cluster stops"
  # It has just joined: what it wrote must not be lost with its power.
  on pve2 sync
  kill -KILL "$(cat pve2.pid)"
  see "^message: Proxmox VE sees these hosts as offline: pve2"
  see "^guests: .*vmid=301; state=No recent measure"
  see "^guests: name=web; vmid=101; state=Running"
  # It may have made a backup of any guest, unless this one is known to be good.
  see "^backups: name=waiting; vmid=202; state=Not known"
  see "^backups: name=web; vmid=101; state=Successful"
  cat seen.txt

  step "it comes back"
  start pve2
  see "$ok"
  see "^backups: name=mail; vmid=301; state=None known"
  see "^guests: name=mail; vmid=301; state=Running; node=pve2"
}

if [ "$2" = host ]; then alone; else together; fi

step "measures"
free -m
df -h "$dir"
du -h ./*.qcow2
[ $failed = no ]
