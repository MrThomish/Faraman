#!/bin/sh
# Follows docs/install.md on this very machine, with the service files, then
# checks that the agent reads a lease of a real Kea, a session of a real OpenVPN
# server, a peer of a real WireGuard and a client of a real chrony, all installed
# from the packages of the system, and the state of the machine, with the result
# of a real AIDE on Debian and Ubuntu, and that the interface manages its accounts
# within the limits of its service.
# On Debian and Ubuntu, apt installs and updates the package from an imitation
# of the releases of GitHub, signed with a key made here.
# It changes the system and cleans nothing: only for a machine made for tests.
# For Debian, Ubuntu, AlmaLinux and Fedora, as root, with TEST_MACHINE=yes:
#   scripts/systemd-test.sh install FILE       a package, or the program alone
#   scripts/systemd-test.sh folder             creates the folder of OpenVPN again
#   scripts/systemd-test.sh restarted          after a restart of the machine
#   scripts/systemd-test.sh switch PACKAGE     from the program alone to a package
#   scripts/systemd-test.sh update NEW OLD     to another package, and back
#   scripts/systemd-test.sh remove             removes a package, then the rest
set -eu
work=/root/faraman-test
if [ "${TEST_MACHINE-}" != yes ] || { [ "$1" = install ] && [ -e /etc/faraman ]; }; then
  echo "this installs services and replaces the configuration of Kea: only for a new machine made for tests" >&2
  exit 1
fi
src=$(realpath "$(dirname "$0")/..")
umask 022
PATH=/usr/local/bin:$PATH # sudo leaves it out on AlmaLinux
. /etc/os-release
case "$ID" in
  debian | ubuntu) kea=kea-dhcp4-server group=_kea chrony=chrony chrony_user=_chrony chrony_conf=/etc/chrony/chrony.conf aide=faraman-aide.socket ;;
  almalinux | fedora) kea=kea-dhcp4 group=kea chrony=chronyd chrony_user=chrony chrony_conf=/etc/chrony.conf aide= ;;
  *) echo "unknown system: $ID" >&2; exit 1 ;;
esac

show() {
  code=$?
  [ -z "${github-}" ] || kill "$github" || true
  if [ $code != 0 ]; then
    journalctl --no-pager --namespace='+faraman' -n 40 -u faraman -u faraman-agent -u $kea -u openvpn-server@server -u $chrony -u 'faraman-aide*' -u 'faraman-chrony*' -u 'faraman-wireguard*' -u wg-quick@wg0
    if command -v ausearch > /dev/null; then ausearch -m avc -ts boot | tail -n 20; fi
  fi
  exit $code
}
trap show EXIT

packages() {
  case "$ID" in
    almalinux | fedora)
      [ "$ID" = fedora ] || dnf -yq install epel-release
      dnf -yq install chrony iproute kea openvpn wireguard-tools
      ;;
    *)
      export DEBIAN_FRONTEND=noninteractive
      apt-get update -q
      apt-get install -qy --no-install-recommends aide aide-common ca-certificates chrony curl gnupg iproute2 kea-dhcp4-server openvpn udhcpc wireguard-tools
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
    --remote 192.0.2.1 1194 --nobind --ca ca.crt --cert faraman-interface.crt --key faraman-interface.key)
}

# The fictional device opens a tunnel, and keeps it open. Its keys are there
# because Ubuntu 26.04 lets wg open no other folder.
keys=/etc/wireguard/test
tunnel() {
  ip -n device link add wg0 type wireguard
  ip netns exec device wg set wg0 private-key $keys/device.key peer "$(cat $keys/server.pub)" preshared-key $keys/shared.key \
    endpoint 192.0.2.1:51820 allowed-ips 198.18.220.1/32 persistent-keepalive 5
  ip -n device address add 198.18.220.2/24 dev wg0
  ip -n device link set wg0 up
}

# no_key FILE... stops if one holds a private or preshared key of WireGuard.
no_key() {
  for key in server.key shared.key; do
    if grep -qFf $keys/$key "$@"; then echo "$key is given away"; exit 1; fi
  done
}

# The keys stay out of the agent, which has no right to ask for them either, and
# out of the logs.
keys_kept() {
  python3 "$src/scripts/machine.py" read-socket /run/faraman-wireguard.sock > socket.txt
  grep -q '^\[end\]$' socket.txt
  journalctl --no-pager --quiet --namespace='+faraman' -o cat > journal.txt
  no_key socket.txt answer.json journal.txt
  if runuser -u faraman-agent -g faraman -- wg show wg0 public-key 2> /dev/null; then echo "the user of the agent can read WireGuard by itself"; exit 1; fi
}

# The daily check of the package, on a small folder: a whole system takes minutes.
# As each night, but for the hour.
aide_check() {
  [ -n "$aide" ] || return 0
  if [ ! -e /etc/aide/aide.conf.whole ]; then
    mv /etc/aide/aide.conf /etc/aide/aide.conf.whole
    printf 'database_in=file:/var/lib/aide/aide.db\ndatabase_out=file:/var/lib/aide/aide.db.new\n/srv/watched p+u+g+s+sha256\n' > /etc/aide/aide.conf
    mkdir /srv/watched
    echo a > /srv/watched/changed-secret; echo b > /srv/watched/removed-secret
    aide_night || true
    aide_says "Check not completed"
    runuser -u _aide -- aide --config=/etc/aide/aide.conf --init > /dev/null
    cp -p /var/lib/aide/aide.db.new /var/lib/aide/aide.db
    aide_night
    aide_says "No difference"
    echo c > /srv/watched/changed-secret; rm /srv/watched/removed-secret; touch /srv/watched/added-1-secret /srv/watched/added-2-secret
    aide_night
  fi
  aide_says "4 differences"
}
aide_night() {
  # The package allows one check a minute.
  systemctl reset-failed dailyaidecheck.service dailyaidecheck-buildcache.service 2> /dev/null || true
  systemctl start dailyaidecheck
}
# aide_says RESULT checks what the agent makes of the last report, without its
# memory, and that no name of a file leaves the socket.
aide_says() {
  python3 "$src/scripts/machine.py" read-socket /run/faraman-aide.sock > aide.txt
  grep -q '^\[end\]$' aide.txt
  if grep -E '/|secret|=' aide.txt; then echo "the report of AIDE is given away"; exit 1; fi
  if runuser -u faraman-agent -g faraman -- cat /var/log/aide/aide.log > /dev/null 2>&1; then echo "the user of the agent can read AIDE by itself"; exit 1; fi
  systemctl restart faraman-agent
  for _ in $(seq 45); do
    if curl -sS --cacert /etc/faraman/ca.crt --cert /etc/faraman/faraman-interface.crt --key /etc/faraman/faraman-interface.key https://127.0.0.1:9443/v1/documents > aide.json 2> /dev/null &&
      [ "$(python3 "$src/scripts/machine.py" integrity < aide.json 2> /dev/null)" = "$1" ]; then
      echo "AIDE: $1"
      return
    fi
    sleep 2
  done
  echo "the agent does not say \"$1\" of AIDE:"; cat aide.txt; exit 1
}

# On the machine of the interface, the agent sees neither its keys nor its files.
apart() {
  agent=$(systemctl show -p MainPID --value faraman-agent) interface=$(systemctl show -p MainPID --value faraman)
  [ "$(ps -o user:20= -p "$agent") $(ps -o user:20= -p "$interface")" = "faraman-agent faraman" ]
  for name in users.key web.key faraman-interface.key; do
    [ -s /etc/faraman/$name ]
    [ ! -s "/proc/$agent/root/etc/faraman/$name" ] || { echo "the agent sees $name"; exit 1; }
  done
  if runuser -u faraman-agent -g faraman -- ls "/proc/$interface/root/" 2> /dev/null; then echo "the agent can look into the interface"; exit 1; fi
  if runuser -u faraman-agent -g faraman -- ls /var/lib/faraman 2> /dev/null; then echo "the agent sees the accounts"; exit 1; fi
}

# chrony forgets its clients when it stops. The agent keeps what the sockets say
# for some minutes: it starts again once there is something to see.
clients() {
  ip netns exec device python3 "$src/scripts/machine.py" ask-time 192.0.2.1
  for _ in $(seq 20); do
    if wg show wg0 latest-handshakes | grep -q '[1-9][0-9]*$'; then break; fi
    sleep 1
  done
  systemctl is-active faraman-agent
  systemctl restart faraman-agent
}

# Puts a version on line, on this machine, as GitHub does with those of the
# repository: https://github.com/MrThomish/Faraman/releases/latest/download/NAME
# leads to another address, and only for the files of the last version.
publish() {
  if [ -z "${github-}" ]; then
    export GNUPGHOME=$work/gnupg
    if [ ! -d gnupg ]; then
      install -d -m 700 gnupg
      for name in "Faraman packages" "Someone else"; do
        gpg --batch --quiet --passphrase "" --quick-generate-key "$name" ed25519 sign never
      done
      gpg --armor --export "Faraman packages" > faraman.asc
    fi
    cat > github.py <<'END'
import http.server, os, urllib.parse
class GitHub(http.server.BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"
    def do_GET(self):
        path, _, query = self.path.partition("?")
        latest = "/MrThomish/Faraman/releases/latest/download/"
        name = urllib.parse.unquote(path.removeprefix(latest) if path.startswith(latest) else query)
        known = name in os.listdir("release")
        if known and not query:
            self.send_response(302)
            self.send_header("Location", "http://localhost:8480/asset?" + urllib.parse.quote(name))
        else:
            self.send_response(200 if known else 404)
        body = open("release/" + name, "rb").read() if known and query else b""
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)
http.server.ThreadingHTTPServer(("127.0.0.1", 8480), GitHub).serve_forever()
END
    python3 github.py 2>> github.log & github=$!
  fi
  rm -rf release
  mkdir release
  # With the package of the other processor when it is there, as in a version:
  # apt must take the right one.
  for path in "${1%_*}"_*.deb; do cp "$path" release/; done
  sh "$src/scripts/build-index.sh" 2026-12-28 faraman.asc release/*.deb
}
sign() {
  rm -f release/InRelease
  gpg --quiet --local-user "$1" --clearsign --output release/InRelease release/Release
}
# Only reads this source, or an upgrade would change the whole system.
only="-o Dir::Etc::SourceList=/dev/null -o Dir::Etc::SourceParts=$work/only -o APT::Get::List-Cleanup=0 -o APT::Update::Error-Mode=any"
apt_update() { apt-get $only update -q; }
apt_upgrade() { apt_update && DEBIAN_FRONTEND=noninteractive apt-get $only upgrade -qy; }

# The part "With apt" of the guide. The address is that of the imitation.
apt_install() {
  publish "$1"
  sign "Faraman packages"
  curl -fsSLo /etc/apt/sources.list.d/faraman.sources --retry 5 --retry-connrefused \
    http://127.0.0.1:8480/MrThomish/Faraman/releases/latest/download/faraman.sources
  sed -i 's|https://github.com|http://127.0.0.1:8480|' /etc/apt/sources.list.d/faraman.sources
  install -d only
  cp /etc/apt/sources.list.d/faraman.sources only/
  apt_update && DEBIAN_FRONTEND=noninteractive apt-get install -qy faraman
}

# apt must refuse everything that the owner of the key did not sign.
refused() {
  if apt_upgrade > apt.log 2>&1; then cat apt.log; echo "accepted: $1"; exit 1; fi
  [ "$(package_version)" = "$first" ] || { echo "installed: $1"; exit 1; }
  echo "refused, $1: $(grep -m 1 '^E: ' apt.log)"
}
forgeries() {
  publish "$1"
  refused "a version that is not signed"
  sign "Someone else"
  refused "a version signed with another key"
  sign "Faraman packages"
  cp release/Packages Packages.right
  sed -i 's/^Section: net/Section: web/' release/Packages
  refused "an index changed after the signature"
  cp Packages.right release/Packages
  printf x | dd of="release/$(basename "$1")" bs=1 seek=1000 conv=notrunc 2> /dev/null
  refused "a package changed after the signature"
  cp "$1" release/
}

# Installs a package, updates to it, or goes back to it, as in the guide.
add() {
  case "$1" in
    *.deb) if [ -d only ]; then apt_upgrade; else apt_install "$1"; fi ;;
    *.rpm) dnf -y install "$1" ;;
  esac > add.log 2>&1 || { cat add.log; exit 1; }
  if grep '^[EW]: ' add.log; then exit 1; fi
}
add_older() {
  case "$1" in
    *.deb) DEBIAN_FRONTEND=noninteractive apt-get install -qy --allow-downgrades "$1" ;;
    *.rpm) dnf -y downgrade "$1" ;;
  esac > add.log 2>&1 || { cat add.log; exit 1; }
}

package_version() {
  if command -v dpkg-query > /dev/null; then dpkg-query -W -f '${Version}' faraman; else rpm -q --qf '%{VERSION}' faraman; fi
}

# What a package creates. It must not start anything before the configuration.
packaged() {
  [ "$(realpath "$(command -v faraman)")" = /usr/bin/faraman ] # Fedora also finds it in /usr/sbin
  [ "$(stat -c '%U %G %a' /etc/faraman /var/lib/faraman | tr '\n' ' ')" = "root faraman 750 faraman faraman 700 " ]
  [ -f /etc/systemd/journald@faraman.conf ]
}

started() { systemctl show -p MainPID --value faraman faraman-agent | grep . | tr '\n' ' '; }

# The answer of the agent must hold the lease, both sessions, the client of chrony
# and the state of the machine. The first count of the updates can be long.
check() {
  for _ in $(seq 45); do
    if curl -sS --cacert /etc/faraman/ca.crt --cert /etc/faraman/faraman-interface.crt --key /etc/faraman/faraman-interface.key https://127.0.0.1:9443/v1/documents > answer.json &&
      grep -q '"192\.0\.2\.100"' answer.json &&
      python3 "$src/scripts/machine.py" < answer.json > machine.txt; then
      echo "the agent shows the lease, both sessions, the client of chrony and the state of the machine"
      cat machine.txt
      keys_kept
      # The rights that the state of the machine needs, and what it used of them.
      [ "$(systemctl show -p MemoryMax --value faraman-agent)" = 536870912 ]
      echo "most memory used by the agent: $(cat "/sys/fs/cgroup$(systemctl show -p ControlGroup --value faraman-agent)/memory.peak" 2> /dev/null || echo unknown)"
      return
    fi
    sleep 2
  done
  cat answer.json machine.txt
  ls -l /run/openvpn-server /var/lib/kea
  exit 1
}

# The assistant gives a port under 1024 to the interface, the guide by hand 8443.
port() { sed -n 's/.*"listen": "[^"]*:\([0-9]*\)".*/\1/p' /etc/faraman/faraman.json; }
site() { if [ "$(port)" = 443 ]; then echo https://localhost; else echo "https://localhost:$(port)"; fi; }

services() {
  systemctl is-active faraman-agent faraman
  apart
  if command -v getenforce > /dev/null; then echo "SELinux: $(getenforce), $(ps -o label= -C faraman | sort -u)"; fi
  runuser -u faraman -- faraman serve -config /etc/faraman/faraman.json -check
  # Active means started: the interface answers a moment later.
  [ "$(curl -sS --retry 10 --retry-connrefused --retry-delay 1 --cacert /etc/faraman/ca.crt -o /dev/null -w '%{http_code}' "$(site)/login")" = 200 ]
  # Its only right over the system: CAP_NET_BIND_SERVICE, and only for a port under 1024.
  if [ "$(port)" -lt 1024 ]; then right=0000000000000400; else right=0000000000000000; fi
  [ "$(sed -n 's/^CapBnd:[[:space:]]*//p' "/proc/$(systemctl show -p MainPID --value faraman)/status")" = $right ]
}

password="correct horse battery"
account() { python3 "$src/scripts/account.py" "$@"; }

# expect CODE ARGUMENT... checks the status of a page.
expect() {
  want=$1; shift
  got=$(curl -sS --cacert /etc/faraman/ca.crt -b cookies -c cookies -o answer.html -w '%{http_code}' "$@")
  [ "$got" = "$want" ] || { echo "$got instead of $want: $*"; cat answer.html; exit 1; }
}

sign_in() {
  expect 303 -d name=admin --data-urlencode "password=$password" -d "code=$(account code "$(cat admin.key)")" "$(site)/login"
  leases="$(site)/s/$(sed -n 's/.*"name": "\(both\|dhcp-vpn-linux-time-wireguard\)".*/\1/p' /etc/faraman/agent.json)/dhcp/leases"
  # An update restarts the interface and the agent. When the agent comes second,
  # the interface soon asks it again.
  for _ in $(seq 5); do
    [ "$(curl -sS --cacert /etc/faraman/ca.crt -b cookies -o /dev/null -w '%{http_code}' "$leases")" = 404 ] || break
    sleep 2
  done
  expect 200 "$leases"
  peers="${leases%/dhcp/leases}/wireguard/peers"
  expect 200 "$peers"
  no_key answer.html
  # The interface reads the agents every 30 seconds. After a restart of the
  # machine, its last reading can be older than the tunnel.
  for _ in $(seq 20); do
    expect 200 "$peers/csv"
    no_key answer.html
    if grep -q '^198\.18\.220\.2,Session open,' answer.html; then return; fi
    sleep 2
  done
  echo "the interface does not show the open session of WireGuard:"; cat answer.html; exit 1
}

# The interface writes the accounts and the certificate of its pages, and
# nothing else.
accounts() {
  sign_in
  # A code works once: the next one confirms the change.
  expect 200 -d name=claire -d role=user -d email=claire@example.org --data-urlencode "current-password=$password" \
    -d "current-code=$(account code "$(cat admin.key)" 30)" "$(site)/admin/new-user"
  grep -q "$(site)/access?key=" answer.html
  [ "$(stat -c '%U %a' /var/lib/faraman/users.json)" = "faraman 600" ]
  if grep -q claire@ /var/lib/faraman/users.json; then echo "the address is in clear"; exit 1; fi
  if runuser -u faraman -- test -w /etc/faraman/users.key; then echo "the service can change its key"; exit 1; fi

  # Another authority signs the certificate, which is tried, then kept.
  made=/var/lib/faraman/certificate
  expect 303 -d names=localhost "$(site)/admin/certificate/new-request"
  [ "$(stat -c '%U %a' $made $made/request.pem | tr '\n' ' ')" = "faraman 700 faraman 600 " ]
  expect 200 "$(site)/admin/certificate/faraman.csr"
  openssl req -batch -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 30 -keyout other.key -out other.pem -subj "/CN=Example Web Authority" 2> /dev/null
  openssl x509 -req -in answer.html -CA other.pem -CAkey other.key -CAcreateserial -days 20 -copy_extensions copy -out signed.pem 2> /dev/null
  expect 303 -F "file=@signed.pem" "$(site)/admin/certificate/import"
  expect 303 --cacert other.pem -X POST "$(site)/admin/certificate/keep"
  [ "$(stat -c '%U %a' $made/web.pem)" = "faraman 600" ]
  faraman certificate show -config /etc/faraman/faraman.json | grep "signed by Example Web Authority"
  # Root brings the original one back, without a restart.
  faraman certificate original -config /etc/faraman/faraman.json
  expect 200 "$(site)/admin/certificate"
}

accounts_kept() {
  faraman user list -config /etc/faraman/faraman.json | tee accounts.txt
  grep -q '^claire ' accounts.txt
  # Sign-ins are in the log of the interface, not in that of the machine.
  journalctl --sync --namespace=faraman
  journalctl --no-pager --namespace=faraman | grep 'signed in' | grep -q 'user=admin'
  if journalctl --no-pager -u faraman | grep -q 'user=admin'; then echo "the log of the machine names people"; exit 1; fi
}

# One machine does everything: a real Kea, a real OpenVPN server and Faraman.
services_to_read() {
  echo "== certificates"
  faraman pki init -dir pki
  faraman pki interface -dir pki
  faraman pki web -dir pki -name web -hosts localhost
  faraman pki agent -dir pki -name both -hosts 127.0.0.1
  faraman pki agent -dir pki -name openvpn -hosts 192.0.2.1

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
  install -m 600 pki/ca.crt pki/faraman-interface.crt pki/faraman-interface.key /etc/openvpn/client/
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
# The same file as in the service of the system, every 2 seconds instead of 60.
status /run/openvpn-server/status-server.log 2
END
  systemctl enable --now openvpn-server@server

  # Without a clock to follow, chrony answers all the same.
  printf '\nallow 192.0.2.0/24\n' >> $chrony_conf
  # On a hardened machine, chrony closes its local port. The assistant must see it.
  if [ $configure = assistant ]; then echo 'cmdport 0' >> $chrony_conf; fi
  systemctl enable $chrony
  systemctl restart $chrony

  (
    umask 077
    mkdir $keys
    cd $keys
    for name in server device absent; do wg genkey > $name.key; wg pubkey < $name.key > $name.pub; done
    wg genpsk > shared.key
    cat > /etc/wireguard/wg0.conf <<END
[Interface]
PrivateKey = $(cat server.key)
ListenPort = 51820
Address = 198.18.220.1/24
[Peer]
PublicKey = $(cat device.pub)
PresharedKey = $(cat shared.key)
AllowedIPs = 198.18.220.2/32
[Peer]
PublicKey = $(cat absent.pub)
AllowedIPs = 198.18.220.3/32, 198.18.230.0/24
END
  )
  systemctl enable --now wg-quick@wg0

  # A service that fails now, and each time the machine starts.
  printf '[Unit]\nDescription=Made-up failure\n[Service]\nType=oneshot\nExecStart=/bin/false\n[Install]\nWantedBy=multi-user.target\n' > /etc/systemd/system/made-up-failure.service
  systemctl enable --now made-up-failure || true
}

# A restart of the VPN server alone empties its file, and must not take it away
# from the agent.
vpn_restarted() {
  systemctl restart openvpn-server@server
  [ "$(stat -c '%U %G %a' /run/openvpn-server/status-server.log)" = "root faraman 640" ]
  runuser -u faraman-agent -g faraman -- cat /run/openvpn-server/status-server.log > /dev/null
}

# The configuration written by hand, as in the guide.
by_hand() {
  echo "== Faraman, configured by hand"
  useradd --system --home-dir /nonexistent --shell /usr/sbin/nologin faraman
  useradd --system --home-dir /nonexistent --shell /usr/sbin/nologin faraman-agent
  install -d -m 750 -o root -g faraman /etc/faraman
  install -d -m 700 -o faraman -g faraman /var/lib/faraman
  cp "$src"/packaging/*.service "$src"/packaging/*.socket /etc/systemd/system/
  cp "$src/packaging/journald@faraman.conf" /etc/systemd/
  cp pki/ca.crt pki/both.* pki/faraman-interface.* pki/web.* /etc/faraman/
  show_aide=
  if [ -n "$aide" ]; then show_aide=', "aide_socket": "/run/faraman-aide.sock"'; fi
  cat > /etc/faraman/agent.json <<END
{
  "name": "both", "listen": "127.0.0.1:9443",
  "tls": { "ca": "/etc/faraman/ca.crt", "cert": "/etc/faraman/both.crt", "key": "/etc/faraman/both.key" },
  "modules": [
    { "id": "dhcp", "type": "kea-dhcp4", "settings": {} },
    { "id": "vpn", "type": "openvpn", "settings": { "status_file": "/run/openvpn-server/status-server.log" } },
    { "id": "linux", "type": "linux", "settings": { "certificates": [ "/etc/faraman/*.crt", "127.0.0.1:8443" ]$show_aide } },
    { "id": "time", "type": "chrony", "settings": { "socket": "/run/faraman-chrony.sock", "clients": true } },
    { "id": "wireguard", "type": "wireguard", "settings": {} }
  ]
}
END
  cat > /etc/faraman/faraman.json <<'END'
{
  "listen": "127.0.0.1:8443", "cert": "/etc/faraman/web.crt", "key": "/etc/faraman/web.key",
  "users_file": "/var/lib/faraman/users.json", "users_key": "/etc/faraman/users.key",
  "agent_tls": { "ca": "/etc/faraman/ca.crt", "cert": "/etc/faraman/faraman-interface.crt", "key": "/etc/faraman/faraman-interface.key" },
  "sources": [ { "id": "both", "name": "Both", "url": "https://127.0.0.1:9443" } ]
}
END
  chown root:faraman /etc/faraman/*
  chmod 640 /etc/faraman/*
  account create "$password" faraman user init -config /etc/faraman/faraman.json > admin.key
  cat > /etc/tmpfiles.d/10-faraman-openvpn.conf <<'END'
d /run/openvpn-server 0710 root faraman -
f /run/openvpn-server/status-server.log 0640 root faraman -
END
  systemd-tmpfiles --create /etc/tmpfiles.d/10-faraman-openvpn.conf
  install -D -m 644 "$src/packaging/agent-linux.conf" /etc/systemd/system/faraman-agent.service.d/linux.conf
  install -m 644 "$src/packaging/agent-socket.conf" /etc/systemd/system/faraman-agent.service.d/socket.conf
  sed -i "s/^User=_chrony$/User=$chrony_user/" /etc/systemd/system/faraman-chrony@.service
  printf '[Service]\nSupplementaryGroups=%s\n' $group > /etc/systemd/system/faraman-agent.service.d/override.conf
  systemctl daemon-reload
  # shellcheck disable=SC2086 # empty on AlmaLinux and Fedora
  systemctl enable --now $aide faraman-chrony.socket faraman-wireguard.socket faraman-agent faraman
  # Without the socket, the module asks the local port of chrony. Some of the
  # other modules have nothing to read yet, which stops the check with an error.
  sed 's|{ "socket": "/run/faraman-chrony.sock", "clients": true }|{}|' /etc/faraman/agent.json > port.json
  if grep -q chrony.sock port.json; then exit 1; fi
  install -m 640 -g faraman port.json /etc/faraman/port.json
  { runuser -u faraman-agent -g faraman -- faraman agent -config /etc/faraman/port.json -check || true; } | tee port.txt
  grep -q '^time: ok$' port.txt
  rm /etc/faraman/port.json
}

# The same machine, configured by the assistant.
assistant() {
  echo "== Faraman, configured by the assistant"
  packaged
  [ "$(systemctl is-enabled faraman faraman-agent | sort -u)" = disabled ]
  [ "$(started)" = "0 0 " ]
  # 443, or the next free port: some machines of GitHub use 443 themselves, and
  # the assistant refuses a port already taken.
  web=443
  while ss -Hltnp "sport = :$web" | grep .; do
    echo "the port $web is already taken on this machine"
    web=$((web + 1))
  done
  # Role, address, port, time zone, then one machine with everything, no option.
  account answer "1|localhost|$web|Europe/Paris|1,2,4,5,6|127.0.0.1|||||||$password|$password" "y" faraman setup > admin.key
  file=/root/faraman-authority/dhcp-vpn-linux-time-wireguard.faraman
  [ "$(stat -c %a /root/faraman-authority $file | tr '\n' ' ')" = "700 600 " ]
  # Every proposed answer fits: files of Kea and OpenVPN, certificates, start,
  # deletion of the file. Only the result of AIDE, where there is one, and the
  # clients of chrony must be asked for.
  { printf '\n\n\n\n%sy\n' "${aide:+y
}"; yes "" | head -n 40; } | faraman setup $file > agent.txt || { cat agent.txt; exit 1; }
  cat agent.txt
  grep -q 'does not answer on its local port' agent.txt
  [ ! -e $file ]
  if faraman setup < /dev/null 2> again.log; then echo "the assistant accepts to start again"; exit 1; fi
}

case "$1" in
  install)
    file=$(realpath "$2")
    install -d -m 700 $work
    cd $work
    echo "== packages"
    packages > packages.log 2>&1 || { tail -n 20 packages.log; exit 1; }
    case "$file" in
      *.deb | *.rpm) configure=assistant; add "$file" ;;
      *) configure=by_hand; install -m 755 "$file" /usr/local/bin/faraman ;;
    esac
    echo "$PRETTY_NAME, Kea $(kea-dhcp4 -v), $(openvpn --version | head -n 1 | cut -d ' ' -f 1-2)"
    network
    services_to_read
    $configure
    echo "== a lease and a session"
    lease
    tunnel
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
    ;;
  restarted)
    cd $work
    echo "== everything started by itself with the machine"
    network
    tunnel
    ;;
  switch)
    echo "== from a manual installation to the package, as in the guide"
    file=$(realpath "$2")
    cd $work
    before=$(started)
    add "$file"
    grep 'installed by hand is still the one in use' add.log
    [ "$(started)" = "$before" ]
    install -d -m 700 /root/faraman-manual
    mv /usr/local/bin/faraman /etc/systemd/system/faraman*.service /etc/systemd/system/faraman*.socket /root/faraman-manual/
    hash -r
    systemctl daemon-reload
    systemctl reenable $aide faraman-chrony.socket faraman-wireguard.socket faraman-agent faraman
    systemctl restart $aide faraman-chrony.socket faraman-wireguard.socket faraman-agent faraman
    packaged
    ;;
  update)
    new=$(realpath "$2") old=$(realpath "$3")
    cd $work
    echo "== a setting of the administrator, then an update and the way back"
    sed -i 's/^MaxRetentionSec=.*/MaxRetentionSec=90day/' /etc/systemd/journald@faraman.conf
    first=$(package_version)
    for file in "$new" "$old"; do
      before=$(started)
      if [ "$file" = "$old" ]; then
        add_older "$file"
      else
        case "$file" in *.deb) forgeries "$file" ;; esac
        add "$file"
      fi
      echo "$(package_version), $before-> $(started)"
      packaged
      grep -q '^MaxRetentionSec=90day' /etc/systemd/journald@faraman.conf
      for pid in $before; do
        case " $(started)" in *" $pid "*) echo "a service was not restarted"; exit 1 ;; esac
      done
      [ "$file" = "$old" ] || [ "$(package_version)" != "$first" ]
    done
    [ "$(package_version)" = "$first" ]
    ;;
  remove)
    cd $work
    echo "== removal"
    if command -v apt-get > /dev/null; then apt-get remove -qy faraman; else dnf -y remove faraman; fi > remove.log 2>&1
    [ ! -e /usr/bin/faraman ]
    # The service that keeps its log would write it again after its deletion.
    [ -z "$(systemctl list-units --plain --no-legend --state=active 'systemd-journald*@faraman.*')" ]
    [ "$(systemctl is-active faraman faraman-agent faraman-aide.socket faraman-chrony.socket faraman-wireguard.socket | sort -u)" = inactive ]
    if ls /etc/systemd/system/multi-user.target.wants /etc/systemd/system/sockets.target.wants | grep faraman; then echo "a service is still enabled"; exit 1; fi
    ls /etc/faraman/faraman.json /etc/faraman/users.key /var/lib/faraman/users.json
    if command -v apt-get > /dev/null; then
      rm /etc/apt/sources.list.d/faraman.sources
      apt-get purge -qy faraman > purge.log 2>&1
      grep 'still holds your configuration' purge.log
      [ -f /etc/faraman/ca.crt ]
      [ ! -e /etc/faraman/users.key ]
      [ ! -e /var/lib/faraman ]
      [ ! -e /etc/systemd/journald@faraman.conf ]
      if ls /var/log/journal | grep '\.faraman$'; then echo "the log of sign-ins is still there"; exit 1; fi
    fi
    rm -rf /etc/faraman /etc/systemd/system/faraman* /var/lib/faraman /var/log/journal/*.faraman
    userdel faraman
    userdel faraman-agent
    echo "all good"
    exit
    ;;
  *) echo "unknown action: $1" >&2; exit 1 ;;
esac
# The other actions have just started the agent, and the clients are still there.
case "$1" in install | restarted) aide_check ;; esac
case "$1" in install | folder | restarted) vpn; clients ;; esac
check
services
case "$1" in
  install)
    echo "== accounts"; accounts; accounts_kept
    echo "== the VPN server restarted alone"; vpn_restarted
    ;;
  restarted | switch | update) echo "== accounts"; sign_in; accounts_kept ;;
esac
echo "all good"
