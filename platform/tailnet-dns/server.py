#!/usr/bin/env python3
"""Answer A records for private tailnet names. Not a recursive resolver."""

from __future__ import annotations

import os
import socket
import struct
import threading

LISTEN = "0.0.0.0"
PORT = 53
TTL = 60
TAILNET_IP = os.environ["TAILNET_IP"]
ZONE = os.environ.get("TAILNET_ZONE", "example.ts.net").strip().lower()
EXTRA_NAMES = {
    name.strip().lower()
    for name in os.environ.get("TAILNET_EXTRA_NAMES", "").split(",")
    if name.strip()
}


def decode_name(packet: bytes, offset: int) -> tuple[str, int]:
    labels: list[str] = []
    jumped = False
    end = offset
    seen = 0
    while True:
        if offset >= len(packet) or seen > 20:
            raise ValueError("bad name")
        seen += 1
        length = packet[offset]
        if length == 0:
            if not jumped:
                end = offset + 1
            break
        if length & 0xC0 == 0xC0:
            if offset + 1 >= len(packet):
                raise ValueError("bad pointer")
            pointer = ((length & 0x3F) << 8) | packet[offset + 1]
            if not jumped:
                end = offset + 2
            offset = pointer
            jumped = True
            continue
        offset += 1
        labels.append(packet[offset : offset + length].decode("ascii").lower())
        offset += length
        if not jumped:
            end = offset
    return ".".join(labels), end


def our_name(name: str) -> bool:
    return name == ZONE or name.endswith("." + ZONE) or name in EXTRA_NAMES


def build_response(query: bytes) -> bytes:
    if len(query) < 12:
        return b""
    tid, flags, qdcount, _, _, _ = struct.unpack("!HHHHHH", query[:12])
    if qdcount != 1:
        return b""
    try:
        qname, offset = decode_name(query, 12)
        qtype, qclass = struct.unpack("!HH", query[offset : offset + 4])
    except (ValueError, struct.error, UnicodeDecodeError):
        return b""
    question = query[12 : offset + 4]
    rcode = 0
    answers = b""
    ancount = 0
    if qclass != 1 or not our_name(qname):
        rcode = 5 if not our_name(qname) else 0
    elif qtype == 1:
        answers = struct.pack("!HHHLH", 0xC00C, 1, 1, TTL, 4) + socket.inet_aton(TAILNET_IP)
        ancount = 1
    header = struct.pack(
        "!HHHHHH",
        tid,
        0x8400 | rcode,
        1,
        ancount,
        0,
        0,
    )
    return header + question + answers


def serve_udp() -> None:
    sock = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
    sock.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
    sock.bind((LISTEN, PORT))
    while True:
        data, addr = sock.recvfrom(4096)
        reply = build_response(data)
        if reply:
            sock.sendto(reply, addr)


def serve_tcp_client(conn: socket.socket) -> None:
    try:
        header = conn.recv(2)
        if len(header) != 2:
            return
        (length,) = struct.unpack("!H", header)
        data = b""
        while len(data) < length:
            chunk = conn.recv(length - len(data))
            if not chunk:
                return
            data += chunk
        reply = build_response(data)
        if reply:
            conn.sendall(struct.pack("!H", len(reply)) + reply)
    finally:
        conn.close()


def serve_tcp() -> None:
    sock = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
    sock.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
    sock.bind((LISTEN, PORT))
    sock.listen(16)
    while True:
        conn, _ = sock.accept()
        threading.Thread(target=serve_tcp_client, args=(conn,), daemon=True).start()


def main() -> None:
    threading.Thread(target=serve_tcp, daemon=True).start()
    serve_udp()


if __name__ == "__main__":
    main()
