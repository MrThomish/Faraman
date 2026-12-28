#!/bin/sh
# Follows docs/install.md on this very machine, with the service files, then
# checks that the agent reads a lease of a real Kea and a session of a real
# OpenVPN server, both installed from the packages of the system.
# It changes the system and cleans nothing: only for a machine made for tests.
# For Debian and Ubuntu, as root.
# Usage: TEST_MACHINE=yes scripts/systemd-test.sh PATH_TO_PLANIER
set -eu
if [ "${TEST_MACHINE-}" != yes ] || [ -e /etc/planier ]; then
  echo "this installs services and replaces the configuration of Kea: only for a new machine made for tests" >&2
  exit 1
fi
src=$(realpath "$(dirname "$0")/..")
install -m 755 "$1" /usr/local/bin/planier
umask 022
cd "$(mktemp -d)"

show() {
  code=$?
  [ $code = 0 ] || {
    journalctl --no-pager -n 40 -u planier -u planier-agent -u kea-dhcp4-server -u openvpn-server@server
    journalctl --no-pager -n 40 --namespace=planier
  }
  exit $code
}
trap show EXIT

echo "== packages"
export DEBIAN_FRONTEND=noninteractive
apt-get update -q > apt.log
apt-get install -qy --no-install-recommends curl iproute2 kea-dhcp4-server openvpn udhcpc >> apt.log 2>&1 || { tail -n 20 apt.log; exit 1; }
. /etc/os-release
echo "$PRETTY_NAME, Kea $(kea-dhcp4 -v), $(openvpn --version | head -n 1 | cut -d ' ' -f 1-2)"

echo "== a network with one fictional device"
ip netns add device
ip link add lan0 type veth peer name eth0 netns device
ip address add 192.0.2.1/24 dev lan0
ip link set lan0 up
ip -n device address add 192.0.2.50/24 dev eth0
ip -n device link set eth0 up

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
systemctl restart kea-dhcp4-server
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
admin=$(python3 "$src/scripts/account.py" create "correct horse battery" planier user init -config /etc/planier/planier.json)
cat > /etc/tmpfiles.d/10-planier-openvpn.conf <<'END'
d /run/openvpn-server 0710 root planier -
f /run/openvpn-server/status-server.log 0640 root planier -
END
systemd-tmpfiles --create /etc/tmpfiles.d/10-planier-openvpn.conf
cp "$src"/packaging/*.service /etc/systemd/system/
cp "$src/packaging/journald@planier.conf" /etc/systemd/
mkdir /etc/systemd/system/planier-agent.service.d
printf '[Service]\nSupplementaryGroups=_kea\n' > /etc/systemd/system/planier-agent.service.d/override.conf
systemctl daemon-reload
systemctl enable --now planier-agent planier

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

echo "== a lease and a session"
ip netns exec device udhcpc -i eth0 -n -q -f -s /bin/true
vpn
check
systemctl is-active planier-agent planier
runuser -u planier -- planier serve -config /etc/planier/planier.json -check

echo "== accounts, within the limits of the service"
# expect CODE ARGUMENT... checks the status of a page.
expect() {
  want=$1; shift
  got=$(curl -sS --cacert pki/ca.crt -b jar -c jar -o answer.html -w '%{http_code}' "$@")
  [ "$got" = "$want" ] || { echo "$got instead of $want: $*"; cat answer.html; exit 1; }
}
base=https://localhost:8443
code() { python3 "$src/scripts/account.py" code "$admin" "$@"; }
expect 303 -d name=admin --data-urlencode "password=correct horse battery" -d "code=$(code)" $base/login
expect 200 $base/s/both/dhcp/leases
expect 303 -d name=Network -d source=both --data-urlencode "current-password=correct horse battery" -d "current-code=$(code 30)" $base/admin/new-group
expect 200 -d name=claire -d role=user -d email=claire@example.org $base/admin/new-user
grep -q "$base/access?key=" answer.html
[ "$(stat -c '%U %a' /var/lib/planier/users.json)" = "planier 600" ]
if grep -q claire@ /var/lib/planier/users.json; then echo "the address is in clear"; exit 1; fi
if runuser -u planier -- test -w /etc/planier/users.key; then echo "the service can change its key"; exit 1; fi
systemctl restart planier
sleep 1
expect 303 $base/admin/users # a restart ends the sessions
planier user list -config /etc/planier/planier.json | tee accounts.txt
grep -q '^claire ' accounts.txt
journalctl --sync --namespace=planier
journalctl --no-pager --namespace=planier | grep 'signed in' | grep -q 'user=admin'
if journalctl --no-pager -u planier | grep -q 'user=admin'; then echo "the log of the machine names people"; exit 1; fi

echo "== the folder of OpenVPN created again, as when the machine starts"
kill "$(cat /run/vpn-client.pid)"
systemctl stop openvpn-server@server
rm -r /run/openvpn-server
systemd-tmpfiles --create --boot --prefix=/run/openvpn-server
[ ! -s /run/openvpn-server/status-server.log ]
systemctl start openvpn-server@server
systemctl restart planier-agent # it keeps its last answer for a moment
sleep 2
vpn
check
echo "all good"
