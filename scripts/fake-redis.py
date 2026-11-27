#!/usr/bin/env python3
"""A minimal RESP2 server for the budget script: answers PING with PONG and
everything else with an error. It prints its port on stdout, then serves until
killed. Not a Redis: it only proves tardis connects and renders."""
import socketserver
import sys


def read_command(f):
    line = f.readline()
    if not line.startswith(b"*"):
        return None
    args = []
    for _ in range(int(line[1:])):
        size = int(f.readline()[1:])
        args.append(f.read(size + 2)[:-2])
    return args


class Handler(socketserver.StreamRequestHandler):
    def handle(self):
        while True:
            try:
                args = read_command(self.rfile)
            except (ValueError, OSError):
                return
            if not args:
                return
            name = args[0].upper()
            if name == b"PING":
                self.wfile.write(b"+PONG\r\n")
            elif name in (b"CLIENT", b"SELECT"):
                self.wfile.write(b"+OK\r\n")
            else:
                self.wfile.write(b"-ERR unknown command\r\n")


class Server(socketserver.ThreadingTCPServer):
    allow_reuse_address = True
    daemon_threads = True


with Server(("127.0.0.1", 0), Handler) as srv:
    print(srv.server_address[1], flush=True)
    srv.serve_forever()
