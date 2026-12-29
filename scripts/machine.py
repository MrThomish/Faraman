"""Checks what an agent says of the machine where systemd-test.sh runs.

machine.py < ANSWER
    prints the state of the machine, or stops with what is missing.
"""
import json
import sys

document = next(d for d in json.load(sys.stdin)["documents"] if d["module"] == "linux")
if document["status"] != "ok":
    sys.exit("%s: %s" % (document["status"], [m["en"] for m in document.get("messages", [])]))

views = {}
for view in document["views"]:
    columns = view["columns"]
    views[view["id"]] = [
        {c["id"]: c.get("states", {}).get(cell, {}).get("label", {}).get("en", cell) for c, cell in zip(columns, row)}
        for row in view["rows"]
    ]

machine = views["machine"][0]
print(", ".join("%s: %s" % (name, value or "?") for name, value in machine.items()))
for view in ("updates", "services", "disks", "certificates"):
    print("%s: %d, for example %s" % (view, len(views[view]), views[view][:1]))

wrong = [name for name in ("name", "system", "kernel", "started", "services", "updates", "lists") if not machine[name]]
if not any(s["name"] == "made-up-failure.service" for s in views["services"]):
    wrong.append("the service that failed")
if not any(d["folder"] == "/" and d["used"] for d in views["disks"]):
    wrong.append("the disk of the system")
if len(views["certificates"]) < 2 or any(c["state"] != "Valid" for c in views["certificates"]):
    wrong.append("the certificates")
if not all(u["installed"] and u["available"] for u in views["updates"]):
    wrong.append("the versions of the updates")
if wrong:
    sys.exit("missing or wrong: " + ", ".join(wrong))
