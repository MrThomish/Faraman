#!/bin/sh
# Follows docs/install.md on this very machine, with the service files, then
# checks that the agent reads a lease of a real Kea and a session of a real
# OpenVPN server, both installed from the packages of the system, and that the
# interface manages its accounts within the limits of its service.
# It changes the system and cleans nothing: only for a machine made for tests.
# For Debian, Ubuntu and AlmaLinux, as root, with TEST_MACHINE=yes:
#   scripts/systemd-test.sh install PATH_TO_PLANIER
#   scripts/systemd-test.sh folder      creates the folder of OpenVPN again
#   scripts/systemd-test.sh restarted   after a restart of the machine
set -eu
work=/root/planier-test
if [ "${TEST_MACHINE-}" != yes ] || { [ "$1" = install ] && [ -e /etc/planier ]; }; then
  echo "this installs services and replaces the configuration of Kea: only for a new machine made for tests" >&2
  exit 1
fi
src=$(realpath "$(dirname "$0")/..")
umask 022
PATH=/usr/local/bin:$PATH # sudo leaves it out on AlmaLinux
. /etc/os-release
case "$ID" in
  debian | ubuntu) kea=kea-dhcp4-server group=_kea ;;
  almalinux) kea=kea-dhcp4 group=kea ;;
  *) echo "unknown system: $ID" >&2; exit 1 ;;
esac

show() {
  code=$?
  if [ $code != 0 ]; then
    journalctl --no-pager --namespace='+planier' -n 40 -u planier -u planier-agent -u $kea -u openvpn-server@server
    if command -v ausearch > /dev/null; then ausearch -m avc -ts boot | tail -n 20; fi
  fi
  exit $code
}
trap show EXIT

packages() {
  case "$ID" in
    almalinux)
      dnf -yq install epel-release
      dnf -yq install iproute kea openvpn
      ;;
    *)
      export DEBIAN_FRONTEND=noninteractive
      apt-get update -q
      apt-get install -qy --no-install-recommends curl iproute2 kea-dhcp4-server openvpn udhcpc
      ;;
  esac
}

# A network with one fictional device.
network() {
  ip netns add device
  ip link add lan0 type veth peer name eth0 netns device
  ip address add 192.0.2.1/24 dev lan0
  ip link set lan0 up
  ip -n device address add 192.0.2.50/24 dev eth0
  ip -n device link set eth0 up
}

lease() {
  if command -v udhcpc > /dev/null; then
    ip netns exec device udhcpc -i eth0 -n -q -f -s /bin/true
  else
    # Comes with Kea. It measures, so it calls the end of a single exchange a loss.
    ip netns exec device perfdhcp -4 -l eth0 -r 1 -n 1 -W 3000000 > perfdhcp.log || true
  fi
}

vpn() {
  (cd /etc/openvpn/client && ip netns exec device openvpn --daemon --writepid /run/vpn-client.pid --client --dev tun --proto udp4 \
    --remote 192.0.2.1 1194 --nobind --ca ca.crt --cert planier-interface.crt --key planier-interface.key)
}

# The answer of the agent must hold the lease and the session. OpenVPN writes
# its sessions once a minute.
check() {
  for _ in $(seq 45); do
    if curl -sS --cacert pki/ca.crt --cert pki/planier-interface.crt --key pki/planier-interface.key https://127.0.0.1:9443/v1/documents > answer.json &&
      grep -q '"192\.0\.2\.100"' answer.json && grep -q '"planier-interface"' answer.json; then
      echo "the agent shows the lease and the session"
      return
    fi
    sleep 2
  done
  cat answer.json
  ls -l /run/openvpn-server /var/lib/kea
  exit 1
}

services() {
  systemctl is-active planier-agent planier
  if command -v getenforce > /dev/null; then echo "SELinux: $(getenforce), $(ps -o label= -C planier | sort -u)"; fi
  runuser -u planier -- planier serve -config /etc/planier/planier.json -check
  [ "$(curl -sS --cacert pki/ca.crt -o /dev/null -w '%{http_code}' https://localhost:8443/login)" = 200 ]
}

password="correct horse battery"
account() { python3 "$src/scripts/account.py" "$@"; }

# expect CODE ARGUMENT... checks the status of a page.
expect() {
  want=$1; shift
  got=$(curl -sS --cacert pki/ca.crt -b cookies -c cookies -o answer.html -w '%{http_code}' "$@")
  [ "$got" = "$want" ] || { echo "$got instead of $want: $*"; cat answer.html; exit 1; }
}

sign_in() {
  expect 303 -d name=admin --data-urlencode "password=$password" -d "code=$(account code "$(cat admin.key)")" https://localhost:8443/login
  expect 200 https://localhost:8443/s/both/dhcp/leases
}

# The interface writes the accounts, and nothing else.
accounts() {
  sign_in
  # A code works once: the next one confirms the change.
  expect 200 -d name=claire -d role=user -d email=claire@example.org --data-urlencode "current-password=$password" \
    -d "current-code=$(account code "$(cat admin.key)" 30)" https://localhost:8443/admin/new-user
  grep -q 'https://localhost:8443/access?key=' answer.html
  [ "$(stat -c '%U %a' /var/lib/planier/users.json)" = "planier 600" ]
  if grep -q claire@ /var/lib/planier/users.json; then echo "the address is in clear"; exit 1; fi
  if runuser -u planier -- test -w /etc/planier/users.key; then echo "the service can change its key"; exit 1; fi
}

accounts_kept() {
  planier user list -config /etc/planier/planier.json | tee accounts.txt
  grep -q '^claire ' accounts.txt
  # Sign-ins are in the log of the interface, not in that of the machine.
  journalctl --sync --namespace=planier
  journalctl --no-pager --namespace=planier | grep 'signed in' | grep -q 'user=admin'
  if journalctl --no-pager -u planier | grep -q 'user=admin'; then echo "the log of the machine names people"; exit 1; fi
}

# Sections 2 to 6 of the guide, for one machine that does everything.
guide() {
  echo "== certificates"
  planier pki init -dir pki
  planier pki interface -dir pki
  planier pki web -dir pki -name web -hosts localhost
  planier pki agent -dir pki -name both -hosts 127.0.0.1
  planier pki agent -dir pki -name openvpn -hosts 192.0.2.1

  echo "== Kea and OpenVPN"
  cat > /etc/kea/kea-dhcp4.conf <<'END'
{ "Dhcp4": {
  "interfaces-config": { "interfaces": [ "lan0" ] },
  "lease-database": { "type": "memfile", "name": "/var/lib/kea/kea-leases4.csv" },
  "subnet4": [ { "id": 1, "subnet": "192.0.2.0/24", "pools": [ { "pool": "192.0.2.100-192.0.2.200" } ] } ]
} }
END
  systemctl enable $kea
  systemctl restart $kea
  install -m 600 pki/ca.crt pki/openvpn.crt pki/openvpn.key /etc/openvpn/server/
  install -m 600 pki/ca.crt pki/planier-interface.crt pki/planier-interface.key /etc/openvpn/client/
  cat > /etc/openvpn/server/server.conf <<'END'
port 1194
proto udp4
dev tun
topology subnet
server 198.51.100.0 255.255.255.0
dh none
ca ca.crt
cert openvpn.crt
key openvpn.key
END
  systemctl enable --now openvpn-server@server

  echo "== Planier, as in the guide"
  useradd --system --home-dir /nonexistent --shell /usr/sbin/nologin planier
  install -d -m 750 -o root -g planier /etc/planier
  cp pki/ca.crt pki/both.* pki/planier-interface.* pki/web.* /etc/planier/
  cat > /etc/planier/agent.json <<'END'
{
  "name": "both", "listen": "127.0.0.1:9443",
  "tls": { "ca": "/etc/planier/ca.crt", "cert": "/etc/planier/both.crt", "key": "/etc/planier/both.key" },
  "modules": [
    { "id": "dhcp", "type": "kea-dhcp4", "settings": {} },
    { "id": "vpn", "type": "openvpn", "settings": { "status_file": "/run/openvpn-server/status-server.log" } }
  ]
}
END
  cat > /etc/planier/planier.json <<'END'
{
  "listen": "127.0.0.1:8443", "cert": "/etc/planier/web.crt", "key": "/etc/planier/web.key",
  "users_file": "/var/lib/planier/users.json", "users_key": "/etc/planier/users.key",
  "agent_tls": { "ca": "/etc/planier/ca.crt", "cert": "/etc/planier/planier-interface.crt", "key": "/etc/planier/planier-interface.key" },
  "sources": [ { "id": "both", "name": "Both", "url": "https://127.0.0.1:9443" } ]
}
END
  chown root:planier /etc/planier/*
  chmod 640 /etc/planier/*
  install -d -m 700 -o planier -g planier /var/lib/planier
  account create "$password" planier user init -config /etc/planier/planier.json > admin.key
  cat > /etc/tmpfiles.d/10-planier-openvpn.conf <<'END'
d /run/openvpn-server 0710 root planier -
f /run/openvpn-server/status-server.log 0640 root planier -
END
  systemd-tmpfiles --create /etc/tmpfiles.d/10-planier-openvpn.conf
  cp "$src"/packaging/*.service /etc/systemd/system/
  cp "$src/packaging/journald@planier.conf" /etc/systemd/
  mkdir /etc/systemd/system/planier-agent.service.d
  printf '[Service]\nSupplementaryGroups=%s\n' $group > /etc/systemd/system/planier-agent.service.d/override.conf
  systemctl daemon-reload
  systemctl enable --now planier-agent planier
}

case "$1" in
  install)
    install -m 755 "$2" /usr/local/bin/planier
    install -d -m 700 $work
    cd $work
    echo "== packages"
    packages > packages.log 2>&1 || { tail -n 20 packages.log; exit 1; }
    echo "$PRETTY_NAME, Kea $(kea-dhcp4 -v), $(openvpn --version | head -n 1 | cut -d ' ' -f 1-2)"
    network
    guide
    echo "== a lease and a session"
    lease
    ;;
  folder)
    cd $work
    echo "== the folder of OpenVPN created again, as when the machine starts"
    kill "$(cat /run/vpn-client.pid)"
    systemctl stop openvpn-server@server
    rm -r /run/openvpn-server
    systemd-tmpfiles --create --boot --prefix=/run/openvpn-server
    [ ! -s /run/openvpn-server/status-server.log ]
    systemctl start openvpn-server@server
    systemctl restart planier-agent # it keeps its last answer for a moment
    sleep 2
    ;;
  restarted)
    cd $work
    echo "== everything started by itself with the machine"
    network
    ;;
esac
vpn
check
services
case "$1" in
  install) echo "== accounts"; accounts; accounts_kept ;;
  restarted) echo "== accounts"; sign_in; accounts_kept ;;
esac
echo "all good"
