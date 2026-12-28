#!/bin/sh
# Installs Planier as an administrator would, in a temporary folder: private
# authority, account, two agents, the interface and an imitation of the
# Proxmox VE API. Then checks the answers.
# Usage: scripts/deploy-test.sh PATH_TO_PLANIER [NUMBER_OF_LEASES]
set -eu
planier=$(realpath "$1")
leases=${2:-1000}
src=$(realpath "$(dirname "$0")/../internal/module")
dir=$(mktemp -d)
cd "$dir"
pids=""
trap 'kill $pids 2>/dev/null || true; rm -rf "$dir"' EXIT

echo "== certificates and account"
"$planier" pki init -dir pki
"$planier" pki agent -dir pki -name dhcp -hosts 127.0.0.1
"$planier" pki agent -dir pki -name vpn -hosts 127.0.0.1
"$planier" pki interface -dir pki
"$planier" pki web -dir pki -name web -hosts localhost,127.0.0.1
if "$planier" pki init -dir pki 2>/dev/null; then echo "the authority was replaced"; exit 1; fi

cat > planier.json <<EOF
{
  "listen": "127.0.0.1:18443", "cert": "pki/web.crt", "key": "pki/web.key",
  "users_file": "accounts/users.json", "users_key": "users.key", "timezone": "Europe/Paris", "refresh": "5s",
  "privacy": { "controller": "Example Company", "contact": "privacy@example.org", "log_days": 180 },
  "agent_tls": { "ca": "pki/ca.crt", "cert": "pki/planier-interface.crt", "key": "pki/planier-interface.key" },
  "sources": [
    { "id": "dhcp", "name": "DHCP", "url": "https://127.0.0.1:19443" },
    { "id": "vpn", "name": "VPN", "url": "https://127.0.0.1:19444" },
    { "id": "pve", "name": "PVE", "module": "proxmox",
      "settings": { "url": "https://127.0.0.1:19445", "ca_file": "pve-root-ca.pem", "token_file": "pve-token" } },
  ]
}
EOF
# totp.py KEY [SECONDS] prints the code of a moment.
cat > totp.py <<'EOF'
import base64, hashlib, hmac, struct, sys, time
def code(key, seconds=0):
    h = hmac.new(base64.b32decode(key), struct.pack(">Q", (int(time.time()) + seconds) // 30), hashlib.sha1).digest()
    o = h[-1] & 15
    return "%06d" % ((struct.unpack(">I", h[o:o+4])[0] & 0x7fffffff) % 10**6)
if __name__ == "__main__": print(code(sys.argv[1], *map(int, sys.argv[2:])))
EOF
# account.py PASSWORD COMMAND... answers the questions of the command, and
# prints the key of the second factor.
cat > account.py <<'EOF'
import re, subprocess, sys, totp
p = subprocess.Popen(sys.argv[2:], stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True)
p.stdin.write((sys.argv[1] + "\n") * 2); p.stdin.flush()
out = ""
while "Code it shows now" not in out:
    c = p.stdout.read(1)
    if not c: sys.exit("the account was not created: " + out)
    out += c
key = re.search(r"Key: (\w+)", out)[1]
p.stdin.write(totp.code(key) + "\n"); p.stdin.close()
if p.wait(): sys.exit("the account was not created")
print(key)
EOF
mkdir accounts
admin=$(python3 account.py "correct horse battery" "$planier" user init -config planier.json)
[ "$(stat -c %a users.key accounts/users.json | tr '\n' ' ')" = "640 600 " ]
if grep -q "$admin" accounts/users.json; then echo "the second factor is in clear"; exit 1; fi
if python3 account.py "correct-horse" "$planier" user init -config planier.json 2>/dev/null; then echo "a weak password was accepted"; exit 1; fi

echo "== accounts of version 0.2.0"
python3 account.py "correct horse battery" "$planier" user add -file old.json -name alice > /dev/null
python3 - <<'EOF'
import json
u = json.load(open("old.json"))["users"][0]
json.dump({"users": [{k: u[k] for k in ("name", "password", "totp")}]}, open("old.json", "w"))
EOF
"$planier" user list -file old.json | grep -q "^alice  *user  *all  *active"
python3 account.py "correct horse battery" "$planier" user init -file old.json -key old.key > /dev/null
"$planier" user list -file old.json -key old.key

echo "== $leases leases"
awk -v n="$leases" -v now="$(date +%s)" 'BEGIN {
  print "address,hwaddr,client_id,valid_lifetime,expire,subnet_id,fqdn_fwd,fqdn_rev,hostname,state,user_context,pool_id"
  for (i = 0; i < n; i++) printf "198.18.%d.%d,02:00:5e:00:%02x:%02x,,86400,%d,1,0,0,device-%d,0,,0\n", i/250, 1+i%250, i/256, i%256, now+43200, i
}' > leases.csv
echo '{"Dhcp4": {"subnet4": [{"id": 1, "subnet": "198.18.0.0/15", "pools": [{"pool": "198.18.0.0/16"}]}]}}' > kea.conf
sed "s/^TIME.*/TIME,x,$(date +%s)/" "$src/openvpn/testdata/status-2.6.14-v2.log" > status.log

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
(umask 077; echo 'planier@pve!test=00000000-0000-4000-8000-000000000000' > pve-token)
python3 - "$src/proxmox/testdata/resources-9.json" 2> pve.log <<'EOF' & pids="$pids $!"
import http.server, ssl, sys
resources = open(sys.argv[1]).read()
class API(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        path = self.path.removeprefix("/api2/json")
        body = {"/version": '{"data":{"version":"9.2.2"}}', "/cluster/resources": resources,
                "/access/permissions": '{"data":{"/":{"VM.Audit":1,"Sys.Audit":1,"Datastore.Audit":1}}}'}.get(path, '{"data":{}}')
        self.send_response(200 if self.headers["Authorization"].startswith("PVEAPIToken=planier@pve!test=") else 401)
        self.end_headers()
        self.wfile.write(body.encode())
server = http.server.ThreadingHTTPServer(("127.0.0.1", 19445), API)
context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
context.load_cert_chain("pve-ssl.pem", "pve-ssl.key")
server.socket = context.wrap_socket(server.socket, server_side=True)
server.serve_forever()
EOF

echo "== start"
"$planier" agent -config dhcp.json -check
"$planier" agent -config vpn.json -check
"$planier" agent -config dhcp.json 2> dhcp.log & dhcp=$!; pids="$pids $dhcp"
"$planier" agent -config vpn.json 2> vpn.log & vpn=$!; pids="$pids $vpn"
sleep 1
"$planier" serve -config planier.json -check
"$planier" serve -config planier.json 2> web.log & web=$!; pids="$pids $web"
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
expect 303 -d name=admin --data-urlencode "password=correct horse battery" -d "code=$(python3 totp.py "$admin")" $base/login
get "$base/s/vpn/vpn/sessions" | grep -q laptop
get "$base/s/pve/pve/guests" | grep -q '>web<'
n=$(get "$base/s/dhcp/dhcp/leases?page=all" | grep -c '<th scope="row">')
[ "$n" = "$leases" ] || { echo "$n rows instead of $leases"; exit 1; }
# The log says who saved a table, and not what this person was looking for.
get -o /dev/null "$base/s/dhcp/dhcp/leases/csv?q=device-7"
grep 'table exported' web.log | grep 'user=admin' | grep -q 'table=dhcp/dhcp/leases'
if grep -q device-7 web.log; then echo "the filter is in the log"; exit 1; fi

echo "== accounts in the interface"
# A code works once: the next one confirms the change.
expect 422 -d name=claire -d role=user $base/admin/new-user
expect 303 -d name=Network -d source=vpn --data-urlencode "current-password=correct horse battery" \
  -d "current-code=$(python3 totp.py "$admin" 30)" $base/admin/new-group
group=$(get $base/admin/groups | sed -n 's|.*/admin/groups/\([a-z0-9-]*\)".*|\1|p' | head -n 1)
expect 200 -d name=claire -d role=user -d "group=$group" $base/admin/new-user
link=$(sed -n 's|.*value="\(https://localhost:18443/access?key=[A-Z2-7]*\)".*|\1|p' answer.html)
jar=claire
expect 200 "$link"
field() { sed -n "s|.*name=\"$1\" value=\"\([^\"]*\)\".*|\1|p" answer.html; }
claire=$(sed -n 's|.*<strong class="key">\([A-Z2-7 ]*\)</strong>.*|\1|p' answer.html | tr -d ' ')
expect 303 -d "key=${link#*=}" --data-urlencode "sealed=$(field sealed)" --data-urlencode "new-password=Tr0uble in Paris" \
  --data-urlencode "again=Tr0uble in Paris" -d "code=$(python3 totp.py "$claire")" $base/access
expect 303 -d name=claire --data-urlencode "password=Tr0uble in Paris" -d "code=$(python3 totp.py "$claire" 30)" $base/login
expect 200 $base/s/vpn/vpn/sessions
expect 404 $base/s/dhcp/dhcp/leases
expect 404 $base/admin/users
jar=admin
expect 303 -X POST $base/admin/users/claire/block
jar=claire
expect 303 $base/
jar=admin
"$planier" user list -config planier.json
[ "$(stat -c %a accounts/users.json)" = 600 ]

# An agent refuses anyone without the certificate of the interface.
if get https://127.0.0.1:19443/v1/documents >/dev/null 2>&1; then echo "the agent answers anyone"; exit 1; fi

echo "== measures"
get -o /dev/null -w "page with $leases leases: %{time_total} s, %{size_download} bytes\n" "$base/s/dhcp/dhcp/leases?page=all"
sleep 12
for i in 1 2 3 4 5; do get -o /dev/null "$base/s/dhcp/dhcp/leases?page=all"; done
for one in "interface $web" "agent-dhcp $dhcp" "agent-vpn $vpn"; do
  set -- $one
  awk -v name="$1" '/VmRSS|VmHWM/ {printf "%s %s %.0f MiB\n", name, $1, $2/1024}' "/proc/$2/status"
done
echo "all good"
