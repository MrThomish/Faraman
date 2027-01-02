"""Checks what an agent says of the machine where systemd-test.sh runs.

machine.py < ANSWER
    prints the state of the machine and of its clock, or stops with what is
    missing, the session of the VPN client included.
machine.py integrity < ANSWER
    prints the result of AIDE.
machine.py ask-time ADDRESS
    asks a server for the time, as its clients do.
machine.py read-socket PATH
    prints what a Unix socket says.
"""
import json
import os
import socket
import sys
import time

if sys.argv[1:2] == ["ask-time"]:
    for _ in range(20):
        with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as s:
            s.settimeout(1)
            try:
                s.connect((sys.argv[2], 123))
                s.send(b"\x23" + bytes(47))  # NTP version 4, from a client
                if len(s.recv(1024)) >= 48:
                    sys.exit()
            except OSError:
                time.sleep(1)  # chrony is starting
    sys.exit("chrony does not give the time")

if sys.argv[1:2] == ["read-socket"]:
    with socket.socket(socket.AF_UNIX) as s:
        s.settimeout(10)
        s.connect(sys.argv[2])
        while part := s.recv(65536):
            sys.stdout.write(part.decode())
    sys.exit()

documents = {d["module"]: d for d in json.load(sys.stdin)["documents"]}


def views(module):
    document = documents[module]
    if document["status"] != "ok":
        sys.exit("%s: %s: %s" % (module, document["status"], [m["en"] for m in document.get("messages", [])]))
    found = {}
    for view in document["views"]:
        columns = view["columns"]
        found[view["id"]] = [
            {c["id"]: c.get("states", {}).get(cell, {}).get("label", {}).get("en", cell) for c, cell in zip(columns, row)}
            for row in view["rows"]
        ]
    return found


def show(facts):
    print(", ".join("%s: %s" % (name, value or "?") for name, value in facts.items()))


if sys.argv[1:2] == ["integrity"]:
    print(views("linux")["integrity"][0]["result"])
    sys.exit()

linux, chrony, wireguard = views("linux"), views("chrony"), views("wireguard")
machine = linux["machine"][0]
show(machine)
for view in ("updates", "services", "disks", "certificates"):
    print("%s: %d, for example %s" % (view, len(linux[view]), linux[view][:1]))
for facts in linux.get("integrity", []):
    show(facts)
print("chrony %s" % documents["chrony"]["service"].get("version", "?"))
show(chrony["clock"][0])
for view in ("sources", "clients"):
    print("%s: %d, for example %s" % (view, len(chrony[view]), chrony[view][:1]))
for peer in wireguard["peers"] + wireguard["interfaces"]:
    show(peer)

wrong = [name for name in ("name", "system", "kernel", "started", "services", "updates", "lists") if not machine[name]]
# The cards that the service of the agent reads are those of this machine. In a
# container none has a driver: the one that leads out of it counts.
net = "/sys/class/net/"
cards = {name: open(net + name + "/address").read().strip() for name in os.listdir(net) if os.path.isdir(net + name)}
real = {address for name, address in cards.items() if os.path.exists(net + name + "/device")}
read = set(documents["linux"]["views"][0]["device"]["macs"][0])
print("network cards: %s" % ", ".join(sorted(read)))
if not read or not read <= set(cards.values()) or real and read != real:
    wrong.append("the network cards")
if not any(s["name"] == "made-up-failure.service" for s in linux["services"]):
    wrong.append("the service that failed")
# Its name is also that of a certificate, so only the sessions count.
if not any("faraman-interface" in row.values() for rows in views("openvpn").values() for row in rows):
    wrong.append("the session of the VPN client")
if not any(d["folder"] == "/" and d["used"] for d in linux["disks"]):
    wrong.append("the disk of the system")
if len(linux["certificates"]) < 2 or any(c["state"] != "Valid" for c in linux["certificates"]):
    wrong.append("the certificates")
if not all(u["installed"] and u["available"] for u in linux["updates"]):
    wrong.append("the versions of the updates")
if any("chrony" in s["name"] for s in linux["services"]):
    wrong.append("a failed service of chrony")
if not chrony["clock"][0]["state"] or not documents["chrony"]["service"].get("version"):
    wrong.append("the clock")
if not any(c["address"] == "192.0.2.50" and c["last"] for c in chrony["clients"]):
    wrong.append("the client of chrony")
if [(p["tunnel-ip"], p["state"], p["real-ip"]) for p in wireguard["peers"]] != [
    ("198.18.220.2", "Session open", "192.0.2.50"), ("198.18.220.3", "Not seen yet", "")] or wireguard["peers"][0]["received"] == "0":
    wrong.append("the peers of WireGuard")
if [(i["name"], i["peers"], i["open"], i["port"]) for i in wireguard["interfaces"]] != [("wg0", "2", "1", "51820")]:
    wrong.append("the interface of WireGuard")
if wrong:
    sys.exit("missing or wrong: " + ", ".join(wrong))
