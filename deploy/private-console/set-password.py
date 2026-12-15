#!/usr/bin/python3
"""Local privileged console credential enrollment; never prints the secret."""
import getpass
import http.client
import json
import os
import re
import socket
import sys


class UnixConnection(http.client.HTTPConnection):
    def connect(self):
        self.sock = socket.socket(socket.AF_UNIX)
        self.sock.settimeout(8)
        self.sock.connect("/var/lib/clusterium-console/admin.sock")


def main():
    if os.geteuid() != 0 or not sys.stdin.isatty():
        sys.exit("Run interactively via an authorized sudo session.")
    user = input("Control username: ")
    if not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9_.-]{0,63}", user):
        sys.exit("Invalid username.")
    password = getpass.getpass("New Control password: ")
    if not 15 <= len(password.encode("utf-8")) <= 128:
        sys.exit("Use a passphrase of 15–128 UTF-8 bytes.")
    if password != getpass.getpass("Repeat password: "):
        sys.exit("Passwords did not match.")
    connection = UnixConnection("localhost", timeout=8)
    try:
        connection.request("POST", "/credentials",
                           json.dumps({"username": user, "password": password}, ensure_ascii=False).encode(),
                           {"Content-Type": "application/json"})
        if connection.getresponse().status != 204:
            sys.exit("Console did not save the credentials.")
    except OSError:
        sys.exit("Could not connect to the local console.")
    finally:
        connection.close()
    print("Control credentials saved. Previous Control sessions were locked.")


if __name__ == "__main__":
    main()
