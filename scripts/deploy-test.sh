#!/bin/sh
# Installs Faraman as an administrator would, in a temporary folder: private
# authority, account, two agents, the interface and imitations of the Proxmox VE
# API and of a mail server. Then checks the answers.
# Usage: scripts/deploy-test.sh PATH_TO_FARAMAN [NUMBER_OF_LEASES]
set -eu
faraman=$(realpath "$1")
leases=${2:-1000}
src=$(realpath "$(dirname "$0")")
testdata=$(realpath "$src/../internal/module")
dir=$(mktemp -d)
cd "$dir"
pids=""
trap 'kill $pids 2>/dev/null || true; rm -rf "$dir"' EXIT

echo "== certificates and account"
"$faraman" pki init -dir pki
"$faraman" pki agent -dir pki -name dhcp -hosts 127.0.0.1
"$faraman" pki agent -dir pki -name vpn -hosts 127.0.0.1
"$faraman" pki interface -dir pki
"$faraman" pki web -dir pki -name web -hosts localhost,127.0.0.1
if "$faraman" pki init -dir pki 2>/dev/null; then echo "the authority was replaced"; exit 1; fi

cat > faraman.json <<EOF
{
  "listen": "127.0.0.1:18443", "cert": "pki/web.crt", "key": "pki/web.key",
  "users_file": "accounts/users.json", "users_key": "users.key", "timezone": "Europe/Paris", "refresh": "5s",
  "privacy": { "controller": "Example Company", "contact": "privacy@example.org", "log_days": 180 },
  "support": "help desk, extension 4242",
  "mail": { "host": "localhost", "port": 18465, "security": "tls", "ca_file": "pki/ca.crt", "from": "faraman@example.org",
    "user": "faraman", "password_file": "mail-password", "url": "https://localhost:18443" },
  "agent_tls": { "ca": "pki/ca.crt", "cert": "pki/faraman-interface.crt", "key": "pki/faraman-interface.key" },
  "sources": [
    { "id": "dhcp", "name": "DHCP", "url": "https://127.0.0.1:19443" },
    { "id": "vpn", "name": "VPN", "url": "https://127.0.0.1:19444" },
    { "id": "pve", "name": "PVE", "module": "proxmox",
      "settings": { "url": "https://127.0.0.1:19445", "ca_file": "pve-root-ca.pem", "token_file": "pve-token" } },
  ]
}
EOF
mkdir accounts
admin=$(python3 "$src/account.py" create "correct horse battery" "$faraman" user init -config faraman.json)
[ "$(stat -c %a users.key accounts/users.json | tr '\n' ' ')" = "640 600 " ]
if grep -q "$admin" accounts/users.json; then echo "the second factor is in clear"; exit 1; fi
if python3 "$src/account.py" create "correct-horse" "$faraman" user init -config faraman.json 2>/dev/null; then echo "a weak password was accepted"; exit 1; fi

echo "== accounts of version 0.2.0"
python3 "$src/account.py" create "correct horse battery" "$faraman" user add -file old.json -name alice > /dev/null
python3 - <<'EOF'
import json
u = json.load(open("old.json"))["users"][0]
json.dump({"users": [{k: u[k] for k in ("name", "password", "totp")}]}, open("old.json", "w"))
EOF
"$faraman" user list -file old.json | grep -q "^alice  *user  *all  *active"
python3 "$src/account.py" create "correct horse battery" "$faraman" user init -file old.json -key old.key > /dev/null
"$faraman" user list -file old.json -key old.key

echo "== $leases leases"
awk -v n="$leases" -v now="$(date +%s)" 'BEGIN {
  print "address,hwaddr,client_id,valid_lifetime,expire,subnet_id,fqdn_fwd,fqdn_rev,hostname,state,user_context,pool_id"
  for (i = 0; i < n; i++) printf "198.18.%d.%d,02:00:5e:00:%02x:%02x,,86400,%d,1,0,0,device-%d,0,,0\n", i/250, 1+i%250, i/256, i%256, now+43200, i
}' > leases.csv
echo '{"Dhcp4": {"subnet4": [{"id": 1, "subnet": "198.18.0.0/15", "pools": [{"pool": "198.18.0.0/16"}]}]}}' > kea.conf
sed "s/^TIME.*/TIME,x,$(date +%s)/" "$testdata/openvpn/testdata/status-2.6.14-v2.log" > status.log

agent() { cat > "$1.json" <<EOF
{ // $1
  "name": "$1", "listen": "127.0.0.1:$2",
  "tls": { "ca": "pki/ca.crt", "cert": "pki/$1.crt", "key": "pki/$1.key" },
  "modules": [ { "id": "$1", "type": "$3", "settings": $4 } ]
}
EOF
}
agent dhcp 19443 kea-dhcp4 '{ "config_file": "kea.conf", "lease_file": "leases.csv" }'
agent vpn 19444 openvpn '{ "status_file": "status.log" }'
echo "== Proxmox VE, with certificates made like its own"
openssl req -batch -days 3650 -new -x509 -nodes -newkey rsa:2048 -keyout pve-root-ca.key -out pve-root-ca.pem \
  -subj "/CN=Proxmox Virtual Environment/OU=00000000-0000-4000-8000-000000000000/O=PVE Cluster Manager CA/" 2>/dev/null
openssl req -batch -new -nodes -newkey rsa:2048 -keyout pve-ssl.key -out pve-ssl.csr -subj "/OU=PVE Cluster Node/O=Proxmox Virtual Environment/CN=pve.example.org" \
  -addext basicConstraints=CA:FALSE -addext extendedKeyUsage=serverAuth \
  -addext "subjectAltName=IP:127.0.0.1,IP:::1,DNS:localhost,IP:192.0.2.30,DNS:pve,DNS:pve.example.org" 2>/dev/null
echo 0000000000000000 > pve-root-ca.srl
openssl x509 -req -in pve-ssl.csr -days 730 -out pve-ssl.pem -CAkey pve-root-ca.key -CA pve-root-ca.pem -CAserial pve-root-ca.srl -copy_extensions copyall 2>/dev/null
(umask 077; echo 'faraman@pve!test=00000000-0000-4000-8000-000000000000' > pve-token)
python3 - "$testdata/proxmox/testdata/resources-9.json" 2> pve.log <<'EOF' & pids="$pids $!"
import http.server, ssl, sys
resources = open(sys.argv[1]).read()
class API(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        path = self.path.removeprefix("/api2/json")
        body = {"/version": '{"data":{"version":"9.2.2"}}', "/cluster/resources": resources,
                "/access/permissions": '{"data":{"/nodes":{"Sys.Audit":1},"/storage":{"Datastore.Audit":1},"/vms":{"VM.Audit":1}}}'}.get(path, '{"data":{}}')
        self.send_response(200 if self.headers["Authorization"].startswith("PVEAPIToken=faraman@pve!test=") else 401)
        self.end_headers()
        self.wfile.write(body.encode())
server = http.server.ThreadingHTTPServer(("127.0.0.1", 19445), API)
context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
context.load_cert_chain("pve-ssl.pem", "pve-ssl.key")
server.socket = context.wrap_socket(server.socket, server_side=True)
server.serve_forever()
EOF

echo "== mail server"
(umask 077; echo 'made-up password' > mail-password)
python3 - 2> smtp.log <<'EOF' & pids="$pids $!"
import base64, email, email.policy, socketserver, ssl
class Mail(socketserver.StreamRequestHandler):
    def say(self, text): self.wfile.write((text + "\r\n").encode())
    def handle(self):
        self.say("220 localhost ESMTP")
        signed_in, to = False, ""
        while line := self.rfile.readline().decode().strip():
            verb = line.split()[0].upper()
            if verb == "EHLO": self.say("250-localhost\r\n250 AUTH PLAIN")
            elif verb == "AUTH":
                signed_in = base64.b64decode(line.split()[2]) == b"\0faraman\0made-up password"
                self.say("235 accepted" if signed_in else "535 refused")
            elif verb == "QUIT": self.say("221 bye"); return
            elif not signed_in: self.say("530 sign in first")
            elif verb == "DATA":
                self.say("354 go on")
                raw = b""
                while (part := self.rfile.readline()) != b".\r\n": raw += part
                m = email.message_from_bytes(raw, policy=email.policy.default)
                with open("mailbox", "a") as f: f.write("%s | %s\n%s\n" % (to, m["Subject"], m.get_content()))
                self.say("250 kept")
            else:
                if verb == "RCPT": to = line
                self.say("250 ok")
context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
context.load_cert_chain("pki/web.crt", "pki/web.key")
class Server(socketserver.ThreadingTCPServer):
    allow_reuse_address = daemon_threads = True
    def get_request(self):
        s, a = super().get_request()
        return context.wrap_socket(s, server_side=True), a
Server(("127.0.0.1", 18465), Mail).serve_forever()
EOF

echo "== start"
"$faraman" agent -config dhcp.json -check
"$faraman" agent -config vpn.json -check
"$faraman" agent -config dhcp.json 2> dhcp.log & dhcp=$!; pids="$pids $dhcp"
"$faraman" agent -config vpn.json 2> vpn.log & vpn=$!; pids="$pids $vpn"
sleep 1
"$faraman" serve -config faraman.json -check | tee check.txt
grep -q "^mail: ok" check.txt && [ ! -e mailbox ]
"$faraman" serve -config faraman.json 2> web.log & web=$!; pids="$pids $web"
sleep 1

jar=admin
get() { curl --noproxy localhost,127.0.0.1 -sS --cacert pki/ca.crt -b $jar.jar -c $jar.jar "$@"; }
# expect CODE ARGUMENT... checks the status of an answer.
expect() {
  want=$1; shift
  got=$(get -o answer.html -w '%{http_code}' "$@")
  [ "$got" = "$want" ] || { echo "$got instead of $want: $*"; cat answer.html; exit 1; }
}
base=https://localhost:18443
get "$base/privacy" | grep -q 'Example Company'
expect 303 -d name=admin --data-urlencode "password=correct horse battery" -d "code=$(python3 "$src/account.py" code "$admin")" $base/login
get "$base/s/vpn/vpn/sessions" | grep -q laptop
[ "$(get "$base/" | grep -c "Faraman agent, version $("$faraman" version | cut -d ' ' -f 2)<")" = 2 ]
get "$base/s/pve/pve/guests" | grep -q '>web<'
n=$(get "$base/s/dhcp/dhcp/leases?page=all" | grep -c '<th scope="row">')
[ "$leases" -le 2000 ] && rows=$leases || rows=100 # larger tables are shown page by page
[ "$n" = "$rows" ] || { echo "$n rows instead of $rows"; exit 1; }
n=$(get "$base/s/dhcp/dhcp/leases/csv" | grep -c device-)
[ "$n" = "$leases" ] || { echo "$n rows in the file instead of $leases"; exit 1; }
# The log says who saved a table, and not what this person was looking for.
get -o /dev/null "$base/s/dhcp/dhcp/leases/csv?q=device-7"
grep 'table exported' web.log | grep 'user=admin' | grep -q 'table=dhcp/dhcp/leases'
if grep -q device-7 web.log; then echo "the filter is in the log"; exit 1; fi

echo "== accounts in the interface"
# A code works once: the next one confirms the change.
expect 422 -d name=claire -d role=user $base/admin/new-user
expect 303 -d name=Network -d source=vpn --data-urlencode "current-password=correct horse battery" \
  -d "current-code=$(python3 "$src/account.py" code "$admin" 30)" $base/admin/new-group
group=$(get $base/admin/groups | sed -n 's|.*/admin/groups/\([a-z0-9-]*\)".*|\1|p' | head -n 1)
expect 200 -d name=claire -d role=user -d "group=$group" $base/admin/new-user
shown() { sed -n 's|.*value="\(https://localhost:18443/access?key=[A-Z2-7]*\)".*|\1|p' answer.html; }
field() { sed -n "s|.*name=\"$1\" value=\"\([^\"]*\)\".*|\1|p" answer.html; }
secret() { sed -n 's|.*<strong class="key">\([A-Z2-7 ]*\)</strong>.*|\1|p' answer.html | tr -d ' '; }
link=$(shown)
jar=claire
expect 200 "$link"
claire=$(secret)
expect 303 -d "key=${link#*=}" --data-urlencode "sealed=$(field sealed)" --data-urlencode "new-password=Tr0uble in Paris" \
  --data-urlencode "again=Tr0uble in Paris" -d "code=$(python3 "$src/account.py" code "$claire")" $base/access
expect 303 -d name=claire --data-urlencode "password=Tr0uble in Paris" -d "code=$(python3 "$src/account.py" code "$claire" 30)" $base/login
expect 200 $base/s/vpn/vpn/sessions
expect 404 $base/s/dhcp/dhcp/leases
expect 404 $base/admin/users

jar=admin
expect 303 -X POST $base/admin/users/claire/block
jar=claire
expect 303 $base/
jar=admin
"$faraman" user list -config faraman.json
[ "$(stat -c %a accounts/users.json)" = 600 ]

echo "== lost second factor"
expect 200 -d name=dora -d role=user -d email=dora@example.org $base/admin/new-user
link=$(shown)
jar=dora
expect 200 "$link"
expect 303 -d "key=${link#*=}" --data-urlencode "sealed=$(field sealed)" --data-urlencode "new-password=Tr0uble in Paris" \
  --data-urlencode "again=Tr0uble in Paris" -d "code=$(python3 "$src/account.py" code "$(secret)")" $base/access
get $base/forgot | grep -q "extension 4242"
expect 303 -d name=nobody -d lost=code $base/forgot
expect 303 -H "Host: other.example.org" -d name=dora -d lost=code $base/forgot
# recipients prints whom the mail server received a message for, and its title.
recipients() { sleep 1; grep '^RCPT' mailbox; }
[ "$(recipients)" = "RCPT TO:<dora@example.org> | Faraman: set up a new second factor" ]
link=$(grep -o 'https://localhost:18443/access?key=[A-Z2-7]*' mailbox)
expect 200 "$link"
expect 303 -d "key=${link#*=}" --data-urlencode "sealed=$(field sealed)" --data-urlencode "current-password=Tr0uble in Paris" \
  -d "code=$(python3 "$src/account.py" code "$(secret)" 30)" $base/access
recipients | tail -n 1 | grep -q 'dora@example.org> | Faraman: your second factor was changed'
grep -q 'message sent' web.log
if grep -qE "dora@|${link#*=}|made-up" web.log; then echo "the log says too much"; exit 1; fi
jar=admin

echo "== certificate of the pages, signed by another authority"
mkdir other
openssl req -batch -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 3650 -keyout other/root.key -out other/root.pem -subj "/CN=Example Root" 2>/dev/null
openssl req -batch -new -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -keyout other/ca.key -out other/ca.csr -subj "/CN=Example Web Authority" 2>/dev/null
printf 'basicConstraints=critical,CA:TRUE,pathlen:0\nkeyUsage=critical,keyCertSign\n' > other/ca.ext
openssl x509 -req -in other/ca.csr -CA other/root.pem -CAkey other/root.key -CAcreateserial -days 1825 -extfile other/ca.ext -out other/ca.pem 2>/dev/null
# seen AUTHORITY HEADER... opens the page as a browser that trusts only this authority.
seen() { authority=$1; shift; curl --noproxy localhost,127.0.0.1 -sS --cacert "$authority" -b admin.jar -c admin.jar "$@" $base/admin/certificate; }
expect 303 -d names=localhost $base/admin/certificate/new-request
get -o other/faraman.csr $base/admin/certificate/faraman.csr
if grep -q PRIVATE other/faraman.csr; then echo "the key left the machine"; exit 1; fi
[ "$(stat -c %a accounts/certificate accounts/certificate/request.pem | tr '\n' ' ')" = "700 600 " ]
openssl req -in other/faraman.csr -noout -verify -text > request.txt 2>&1
grep -q "DNS:localhost" request.txt && grep -q "TLS Web Server Authentication" request.txt
openssl x509 -req -in other/faraman.csr -CA other/ca.pem -CAkey other/ca.key -CAcreateserial -days 365 -copy_extensions copy -out other/faraman.pem 2>/dev/null
cat other/faraman.pem other/ca.pem > other/chain.pem
expect 422 -F "file=@other/faraman.csr" $base/admin/certificate/import
expect 303 -F "file=@other/chain.pem" $base/admin/certificate/import
if seen pki/ca.crt > /dev/null 2>&1; then echo "the original certificate still serves"; exit 1; fi
[ ! -e accounts/certificate/web.pem ]     # on trial: nothing is written yet
if seen other/root.pem -D - | grep -qi strict-transport; then echo "browsers insist on a certificate on trial"; exit 1; fi
curl --noproxy localhost -sS --cacert other/root.pem -b admin.jar -c admin.jar -o /dev/null -X POST $base/admin/certificate/keep
[ "$(stat -c %a accounts/certificate/web.pem)" = 600 ] && [ ! -e accounts/certificate/request.pem ]
seen other/root.pem -D - | grep -qi strict-transport
"$faraman" certificate show -config faraman.json | tee certificate.txt
grep -q "signed by Example Web Authority" certificate.txt
"$faraman" serve -config faraman.json -check | grep -q "signed by Example Web Authority"     # as after a restart
# When browsers refuse the pages, the command line brings the original one back.
"$faraman" certificate original -config faraman.json
seen pki/ca.crt | grep -q "Faraman private authority"
"$faraman" certificate original -config faraman.json | grep -q "Nothing to do"
grep 'certificate of the pages' web.log | sed 's/.*action=//'
if grep -qE "BEGIN|MII" web.log; then echo "the log holds a certificate or a key"; exit 1; fi

# An agent refuses anyone without the certificate of the interface.
if get https://127.0.0.1:19443/v1/documents >/dev/null 2>&1; then echo "the agent answers anyone"; exit 1; fi

echo "== many connections"
# Whoever opens too many loses their oldest ones, and the others still get in.
python3 - <<'EOF'
import socket, ssl
def closed(s):
    s.settimeout(1)
    try: return s.recv(1) == b""
    except TimeoutError: return False
    except ConnectionResetError: return True
for port, most in (18443, 400), (19443, 50):
    many = [socket.create_connection(("127.0.0.1", port)) for _ in range(most + 100)]
    if not closed(many[0]) or closed(many[-1]): raise SystemExit("connections to port %d have no limit" % port)
    for s in many: s.close()
context = ssl.create_default_context(cafile="pki/ca.crt")
context.set_alpn_protocols(["h2", "http/1.1"])
with context.wrap_socket(socket.create_connection(("127.0.0.1", 18443)), server_hostname="localhost") as s:
    if s.selected_alpn_protocol() != "http/1.1": raise SystemExit("HTTP/2 is offered")
EOF
expect 200 $base/

echo "== measures"
get -o /dev/null -w "page with $leases leases: %{time_total} s, %{size_download} bytes\n" "$base/s/dhcp/dhcp/leases?page=all"
sleep 12
for i in 1 2 3 4 5; do get -o /dev/null "$base/s/dhcp/dhcp/leases?page=all"; done
for one in "interface $web" "agent-dhcp $dhcp" "agent-vpn $vpn"; do
  set -- $one
  awk -v name="$1" '/VmRSS|VmHWM/ {printf "%s %s %.0f MiB\n", name, $1, $2/1024}' "/proc/$2/status"
done
echo "all good"
