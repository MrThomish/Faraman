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
import time


def code(key, seconds=0):
    step = struct.pack(">Q", (int(time.time()) + int(seconds)) // 30)
    h = hmac.new(base64.b32decode(key), step, hashlib.sha1).digest()
    o = h[-1] & 15
    return "%06d" % ((struct.unpack(">I", h[o : o + 4])[0] & 0x7FFFFFFF) % 10**6)


def answer(before, after, *command):
    p = subprocess.Popen(command, stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True)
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
    if p.wait():
        sys.exit("the account was not created: " + out + rest)
    return key


def create(password, *command):
    return answer(password + "|" + password, "", *command)


print({"code": code, "create": create, "answer": answer}[sys.argv[1]](*sys.argv[2:]))
