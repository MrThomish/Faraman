#!/bin/sh
# Follows docs/container.md with an image: folders, assistant, start, sign-in,
# update and return. An agent runs beside it, on this machine, with made-up
# leases. Works in a temporary folder and removes its containers at the end.
# Needs root, for the owner of the folders.
# Usage: scripts/image-test.sh IMAGE_FILE COMPOSE_FILE PROGRAM [docker|podman]
set -eu
umask 022
file=$(realpath "$1")
compose=$(realpath "$2")
faraman=$(realpath "$3")
engine=${4:-docker}
src=$(realpath "$(dirname "$0")")
dir=$(mktemp -d)
cd "$dir"
cp "$compose" compose.yaml
pids=""
trap 'kill $pids 2> /dev/null || true; $engine compose down > /dev/null 2>&1 || true; cd /; rm -rf "$dir"' EXIT

fail() { echo "image-test: $*" >&2; exit 1; }
# podman-compose only knows the service "console" when its profile is named.
case $engine in podman) profile="--profile console" ;; *) profile="" ;; esac
console() { $engine compose $profile run --rm -T console "$@" 2> console.log || { cat console.log >&2; return 1; }; }
up() { $engine compose up -d > up.log 2>&1 || { cat up.log; exit 1; }; }
account() { python3 "$src/account.py" "$@"; }
# The address of this machine, which the container uses to reach the agent.
host=$(hostname -I | cut -d ' ' -f 1)
password="correct horse battery"

echo "== image"
$engine load -i "$file"
image=$(sed -n 's/^ *image: //p' compose.yaml | head -n 1)
[ "$($engine image inspect -f '{{.Config.User}}' "$image")" = 65532:65532 ]
$engine create --name faraman-content "$image" > /dev/null
$engine export faraman-content > content.tar
$engine rm faraman-content > /dev/null
tar -xOf content.tar usr/bin/faraman | cmp - "$faraman" || fail "the image holds another program"
[ "$(tar -xOf content.tar etc/ssl/certs/ca-certificates.crt | grep -c BEGIN)" -gt 50 ]
rm content.tar

echo "== folders"
mkdir config data authority
if console setup < /dev/null 2> refused.log; then fail "the assistant started without its folders"; fi
grep -q 'chown 65532:65532 config data authority' refused.log
chown 65532:65532 config data authority
chmod 700 config data authority

echo "== assistant"
# Address, port, time zone, then a machine with Kea (localhost is refused), no option.
answers="$host,localhost||Europe/Paris|1|localhost|$host|||||||$password|$password"
key=$(timeout 60 python3 "$src/account.py" answer "$answers" "" $engine compose $profile run --rm -T console setup 2> console.log) || { cat console.log; exit 1; }
find config data authority -type f -printf '%m %U:%G %p\n' | sort -k 3
[ -z "$(find config data authority ! -user 65532)" ]
[ -z "$(find config data authority -type f -perm /007)" ]
if console setup < /dev/null 2> refused.log; then fail "the assistant starts again"; fi
grep -q 'already has config/faraman.json' refused.log

echo "== agent, on the machine"
python3 - "$src" <<'END'
import json, time
i = json.load(open("authority/dhcp.faraman"))
for name in ("ca", "cert", "key"):
    open("agent-%s.pem" % name, "w").write(i[name])
open("leases.csv", "w").write("address,hwaddr,client_id,valid_lifetime,expire,subnet_id,fqdn_fwd,fqdn_rev,hostname,state,user_context,pool_id\n"
    "198.18.0.1,02:00:5e:00:00:01,,86400,%d,1,0,0,device-1,0,,0\n" % (time.time() + 43200))
json.dump({"Dhcp4": {"subnet4": [{"id": 1, "subnet": "198.18.0.0/15", "pools": [{"pool": "198.18.0.0/16"}]}]}}, open("kea.conf", "w"))
json.dump({"name": i["name"], "listen": ":%d" % i["port"], "tls": {"ca": "agent-ca.pem", "cert": "agent-cert.pem", "key": "agent-key.pem"},
    "modules": [{"id": "dhcp", "type": "kea-dhcp4", "settings": {"config_file": "kea.conf", "lease_file": "leases.csv"}}]}, open("agent.json", "w"))
END
"$faraman" agent -config agent.json > agent.log 2>&1 & pids=$!
for _ in $(seq 20); do if grep -q "agent started" agent.log; then break; fi; sleep 0.2; done
grep -q "agent started" agent.log || { cat agent.log; exit 1; }
console serve -config /etc/faraman/faraman.json -check | tee check.log
grep -q '^dhcp: ok' check.log

page() { curl -sS --noproxy '*' --cacert config/ca.crt --resolve "localhost:8443:127.0.0.1" -b cookies -c cookies "$@"; }
# A code works once, but a restart forgets it.
sign_in() {
  for _ in $(seq 50); do if page -o /dev/null https://localhost:8443/login 2> /dev/null; then break; fi; sleep 0.2; done
  [ "$(page -o /dev/null -w '%{http_code}' -d name=admin --data-urlencode "password=$password" -d "code=$(account code "$key")" https://localhost:8443/login)" = 303 ]
  for _ in $(seq 25); do
    page https://localhost:8443/s/dhcp/dhcp/leases > answer.html
    if grep -q device-1 answer.html; then return; fi
    sleep 0.2
  done
  cat answer.html; fail "the lease does not appear"
}

echo "== interface"
up
sign_in
pid=$($engine inspect -f '{{.State.Pid}}' "$($engine compose ps -q 2> ps.log | head -n 1)")
grep -E '^(Uid|CapEff|NoNewPrivs|VmRSS)' "/proc/$pid/status"
[ "$(awk '/^(CapEff|NoNewPrivs)/ {printf "%s ", $2}' "/proc/$pid/status")" = "0000000000000000 1 " ]
# Only the folder of the accounts can be written, and the authority is absent.
awk '$5 == "/" || $5 ~ "^/(etc|var/lib)/faraman$" {print $5, substr($6, 1, 2)}' "/proc/$pid/mountinfo" | sort > mounts
printf '%s\n' "/ ro" "/etc/faraman ro" "/var/lib/faraman rw" | cmp - mounts || { cat mounts; fail "wrong rights on the folders"; }
if grep -q authority "/proc/$pid/mountinfo"; then fail "the service sees the authority"; fi
before=$(sha256sum data/users.json)
[ "$(page -o answer.html -w '%{http_code}' -d name=claire -d role=user --data-urlencode "current-password=$password" \
  -d "current-code=$(account code "$key" 30)" https://localhost:8443/admin/new-user)" = 200 ]
[ "$(sha256sum data/users.json)" != "$before" ] || fail "the account was not written"
[ "$(page -o /dev/null -w '%{http_code}' -d names=localhost https://localhost:8443/admin/certificate/new-request)" = 303 ]
[ "$(stat -c '%u %a' data/certificate/request.pem)" = "65532 600" ] || fail "the request of a certificate was not written"
console certificate show -config /etc/faraman/faraman.json | grep '^certificate: the original one'
console certificate original -config /etc/faraman/faraman.json | grep '^Nothing to do'
$engine compose logs 2>&1 | grep -E 'signed in|accounts changed'

echo "== update and return"
$engine tag "$image" faraman:later
sed -i.before "s|image: .*|image: faraman:later|" compose.yaml
up
[ "$($engine inspect -f '{{.Config.Image}}' "$($engine compose ps -q 2> ps.log | head -n 1)" | sed 's|.*/||')" = faraman:later ]
sign_in
mv compose.yaml.before compose.yaml
up
sign_in
console user list -config /etc/faraman/faraman.json | grep claire
$engine compose down > /dev/null 2>&1
$engine rmi faraman:later > /dev/null
echo "all good"
