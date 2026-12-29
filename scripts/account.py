"""What a person does with their phone and keyboard, for the tests.

account.py code KEY [SECONDS]
    prints the code of the second factor, now or in SECONDS.
account.py create PASSWORD COMMAND...
    answers the questions of a command that creates an account, and prints the
    key of its second factor.
account.py answer BEFORE AFTER COMMAND...
    the same, when other questions come before and after: BEFORE and AFTER hold
    the answers, separated by "|", passwords included.
"""
import base64
import hashlib
import hmac
import re
import struct
import subprocess
import sys
import threading
import time

LIMIT = 60  # seconds that a command may take, far more than it needs


def code(key, seconds=0):
    step = struct.pack(">Q", (int(time.time()) + int(seconds)) // 30)
    h = hmac.new(base64.b32decode(key), step, hashlib.sha1).digest()
    o = h[-1] & 15
    return "%06d" % ((struct.unpack(">I", h[o : o + 4])[0] & 0x7FFFFFFF) % 10**6)


def answer(before, after, *command):
    p = subprocess.Popen(command, stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True)

    # A command that waits for one more answer would stop the test without a
    # word. This shows what was running, and what it had said until then.
    def late():
        print(f"no end after {LIMIT} seconds:", file=sys.stderr, flush=True)
        subprocess.run(["ps", "-eo", "pid,ppid,etimes,stat,wchan:20,args", "--forest"], stdout=sys.stderr)
        subprocess.run(["pkill", "-KILL", "-P", str(p.pid)])
        p.kill()

    limit = threading.Timer(LIMIT, late)
    limit.daemon = True
    limit.start()
    p.stdin.write(before.replace("|", "\n") + "\n")
    p.stdin.flush()
    out = ""
    while "Code it shows now" not in out:
        c = p.stdout.read(1)
        if not c:
            sys.exit("the account was not created: " + out)
        out += c
    key = re.search(r"Key: (\w+)", out)[1]
    p.stdin.write(code(key) + "\n" + after.replace("|", "\n"))
    p.stdin.close()
    rest = p.stdout.read()
    limit.cancel()
    if p.wait():
        sys.exit("the account was not created: " + out + rest)
    return key


def create(password, *command):
    return answer(password + "|" + password, "", *command)


print({"code": code, "create": create, "answer": answer}[sys.argv[1]](*sys.argv[2:]))
