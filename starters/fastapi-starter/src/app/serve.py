"""Start uvicorn on a dual-stack socket (IPv4 and IPv6) on port 8000.

`uvicorn --host ::` alone is IPv6-only, because asyncio sets IPV6_V6ONLY=1.
Bind the socket here with IPV6_V6ONLY=0 and hand it to uvicorn.
"""
import socket

import uvicorn


def main() -> None:
    sock = socket.socket(socket.AF_INET6, socket.SOCK_STREAM)
    sock.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
    sock.setsockopt(socket.IPPROTO_IPV6, socket.IPV6_V6ONLY, 0)
    sock.bind(("::", 8000))
    uvicorn.Server(uvicorn.Config("app.main:app", log_level="info")).run(sockets=[sock])


if __name__ == "__main__":
    main()
