import socket

import uvicorn

# Bind `::` dual-stack. uvicorn's own host="::" sets IPV6_V6ONLY, so IPv4 clients
# (docker -p, IPv4 probes) are refused. Pass our own socket with V6ONLY off.
sock = socket.socket(socket.AF_INET6, socket.SOCK_STREAM)
sock.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
sock.setsockopt(socket.IPPROTO_IPV6, socket.IPV6_V6ONLY, 0)
sock.bind(("::", 8000))
uvicorn.Server(uvicorn.Config("desk.app:app", host="::", port=8000)).run(sockets=[sock])
