"""Native RFC 6455 WebSocket framing, masking, and handshake client."""

from __future__ import annotations

import base64
import hashlib
import json
import logging
import os
import struct
from typing import Any

logger = logging.getLogger("chrome_dev_runner.ws_client")

WS_GUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"


def compute_ws_accept(key: str) -> str:
    """Compute RFC 6455 Sec-WebSocket-Accept header value from client key."""
    combined = key.strip() + WS_GUID
    digest = hashlib.sha1(combined.encode("utf-8")).digest()
    return base64.b64encode(digest).decode("utf-8")


def format_frame(payload: str | bytes, opcode: int = 0x1, mask: bool = True) -> bytes:
    """Format an RFC 6455 WebSocket frame with optional 4-byte XOR masking."""
    if isinstance(payload, str):
        payload_bytes = payload.encode("utf-8")
    else:
        payload_bytes = bytes(payload)

    length = len(payload_bytes)
    first_byte = 0x80 | (opcode & 0x0F)
    mask_bit = 0x80 if mask else 0x00

    header = bytearray([first_byte])
    if length < 126:
        header.append(mask_bit | length)
    elif length <= 0xFFFF:
        header.append(mask_bit | 126)
        header.extend(struct.pack(">H", length))
    else:
        header.append(mask_bit | 127)
        header.extend(struct.pack(">Q", length))

    if mask:
        mask_key = os.urandom(4)
        header.extend(mask_key)
        masked_payload = bytes(b ^ mask_key[i % 4] for i, b in enumerate(payload_bytes))
        header.extend(masked_payload)
    else:
        header.extend(payload_bytes)

    return bytes(header)


def decode_frame(raw_data: bytes) -> tuple[int, bytes]:
    """Decode an RFC 6455 WebSocket frame into opcode and unmasked payload bytes."""
    if len(raw_data) < 2:
        raise ValueError("Frame data too short")

    first_byte = raw_data[0]
    second_byte = raw_data[1]

    opcode = first_byte & 0x0F
    has_mask = bool(second_byte & 0x80)
    length = second_byte & 0x7F

    offset = 2
    if length == 126:
        if len(raw_data) < offset + 2:
            raise ValueError("Frame truncated in 16-bit extended length")
        length = struct.unpack(">H", raw_data[offset : offset + 2])[0]
        offset += 2
    elif length == 127:
        if len(raw_data) < offset + 8:
            raise ValueError("Frame truncated in 64-bit extended length")
        length = struct.unpack(">Q", raw_data[offset : offset + 8])[0]
        offset += 8

    if has_mask:
        if len(raw_data) < offset + 4:
            raise ValueError("Frame truncated in mask key")
        mask_key = raw_data[offset : offset + 4]
        offset += 4
        payload_data = raw_data[offset : offset + length]
        payload = bytes(b ^ mask_key[i % 4] for i, b in enumerate(payload_data))
    else:
        payload = raw_data[offset : offset + length]

    return opcode, payload


def perform_handshake(sock: Any, host: str, port: int, path: str) -> bool:
    """Perform RFC 6455 HTTP upgrade handshake over connected socket."""
    key = base64.b64encode(os.urandom(16)).decode("ascii")
    expected_accept = compute_ws_accept(key)

    host_header = f"Host: [{host}]:{port}" if ":" in host and not host.startswith("[") else f"Host: {host}:{port}"
    request_lines = [
        f"GET {path} HTTP/1.1",
        host_header,
        "Upgrade: websocket",
        "Connection: Upgrade",
        f"Sec-WebSocket-Key: {key}",
        "Sec-WebSocket-Version: 13",
        "",
        "",
    ]
    request_data = "\r\n".join(request_lines).encode("latin1")
    sock.sendall(request_data)

    response = bytearray()
    while b"\r\n\r\n" not in response:
        chunk = sock.recv(4096)
        if not chunk:
            raise ConnectionError("Connection closed during WebSocket handshake")
        response.extend(chunk)
        if len(response) > 65536:
            raise ConnectionError("Handshake response headers too large")

    header_block = bytes(response).split(b"\r\n\r\n", 1)[0].decode("latin1", errors="replace")
    lines = header_block.split("\r\n")
    if not lines:
        raise ConnectionError("Empty handshake response")

    status_line = lines[0]
    parts = status_line.split(None, 2)
    if len(parts) < 2 or parts[1] != "101":
        logger.error(
            json.dumps(
                {
                    "event": "ws_handshake",
                    "host": host,
                    "port": port,
                    "status": "rejected",
                    "status_line": status_line,
                }
            )
        )
        raise ConnectionError(f"WebSocket handshake failed: {status_line}")

    for line in lines[1:]:
        if line.lower().startswith("sec-websocket-accept:"):
            actual_accept = line.split(":", 1)[1].strip()
            if actual_accept != expected_accept:
                raise ConnectionError("Sec-WebSocket-Accept key mismatch")

    logger.info(
        json.dumps(
            {
                "event": "ws_handshake",
                "host": host,
                "port": port,
                "path": path,
                "status": "success",
            }
        )
    )
    return True
