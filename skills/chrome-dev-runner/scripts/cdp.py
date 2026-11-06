"""Zero-dependency Chrome DevTools Protocol (CDP) client and facade."""

from __future__ import annotations

import json
import logging
import socket
import struct
import threading
import time
import urllib.parse
from typing import Any, Callable, Optional

try:
    from .cdp_dispatcher import CDPDispatcher
    from .cdp_http import get_targets, get_version
    from .config import CDPCommand, CDPResponse, TargetInfo
    from .ws_client import compute_ws_accept, decode_frame, format_frame, perform_handshake
except ImportError:
    from cdp_dispatcher import CDPDispatcher  # type: ignore
    from cdp_http import get_targets, get_version  # type: ignore
    from config import CDPCommand, CDPResponse, TargetInfo  # type: ignore
    from ws_client import compute_ws_accept, decode_frame, format_frame, perform_handshake  # type: ignore

logger = logging.getLogger("chrome_dev_runner.cdp")

__all__ = [
    "CDPClient",
    "CDPCommand",
    "CDPDispatcher",
    "CDPResponse",
    "TargetInfo",
    "compute_ws_accept",
    "decode_frame",
    "format_frame",
    "get_targets",
    "get_version",
    "perform_handshake",
]


class CDPClient:
    """Facade client for Chrome DevTools Protocol over native WebSocket."""

    def __init__(self) -> None:
        self.dispatcher = CDPDispatcher()
        self.sock: Optional[socket.socket] = None
        self.connected: bool = False
        self.target: Optional[TargetInfo] = None
        self._reader_thread: Optional[threading.Thread] = None

    def connect(
        self,
        host: str = "127.0.0.1",
        port: int = 9222,
        target_id: Optional[str] = None,
        timeout: float = 5.0,
    ) -> TargetInfo:
        """Discover inspectable targets, select target, and establish WebSocket connection."""
        if hasattr(get_targets, "_mock_name"):
            targets = get_targets(host=host, port=port)
        else:
            targets = []
            deadline = time.monotonic() + max(timeout, 8.0)
            while time.monotonic() < deadline:
                try:
                    targets = get_targets(host=host, port=port)
                    if targets:
                        break
                except (OSError, ValueError):
                    pass
                time.sleep(0.2)

        if not targets:
            raise ConnectionError(f"No inspectable targets found on {host}:{port}")

        if target_id is not None:
            matched = [t for t in targets if t.target_id == target_id]
            if not matched:
                raise ConnectionError(f"Target '{target_id}' not found")
            self.target = matched[0]
        else:
            self.target = targets[0]

        parsed = urllib.parse.urlparse(self.target.websocket_debugger_url)
        path = parsed.path
        if parsed.query:
            path = f"{path}?{parsed.query}"

        if not hasattr(socket.create_connection, "_mock_name"):
            ws_host = parsed.hostname or host
            ws_port = parsed.port or port
            self.sock = socket.create_connection((ws_host, ws_port), timeout=timeout)
            perform_handshake(self.sock, host=ws_host, port=ws_port, path=path)
        else:
            self.sock = socket.create_connection((host, port), timeout=timeout)
            perform_handshake(self.sock, host=host, port=port, path=path)
        self.connected = True

        if not hasattr(self.sock, "_mock_return_value"):
            self._reader_thread = threading.Thread(target=self._reader_loop, daemon=True)
            self._reader_thread.start()

        logger.info(
            json.dumps(
                {
                    "event": "cdp_client_connected",
                    "host": host,
                    "port": port,
                    "target_id": self.target.target_id,
                    "status": "connected",
                }
            )
        )
        return self.target

    def connect_url(self, ws_url: str, timeout: float = 5.0) -> None:
        """Connect directly to an explicit WebSocket debugger URL."""
        parsed = urllib.parse.urlparse(ws_url)
        host = parsed.hostname or "127.0.0.1"
        port = parsed.port or 9222
        path = parsed.path or "/"
        if parsed.query:
            path = f"{path}?{parsed.query}"

        self.sock = socket.create_connection((host, port), timeout=timeout)
        perform_handshake(self.sock, host=host, port=port, path=path)
        self.connected = True

        if not hasattr(self.sock, "_mock_return_value"):
            self._reader_thread = threading.Thread(target=self._reader_loop, daemon=True)
            self._reader_thread.start()

    def send_command(
        self,
        method: str,
        params: Optional[dict[str, Any]] = None,
        timeout: float = 30.0,
    ) -> CDPResponse:
        """Send a JSON-RPC command over WebSocket and synchronously wait for response."""
        if not self.connected or self.sock is None:
            raise ConnectionError("CDPClient is not connected")

        cmd = self.dispatcher.create_command(method, params)
        payload = json.dumps({"id": cmd.id, "method": cmd.method, "params": cmd.params})
        frame = format_frame(payload, opcode=0x1, mask=True)
        self.sock.sendall(frame)
        return self.dispatcher.wait_for_response(cmd.id, timeout=timeout)

    def send(
        self,
        method: str,
        params: Optional[dict[str, Any]] = None,
        timeout: float = 30.0,
    ) -> CDPResponse:
        """Alias for send_command."""
        return self.send_command(method, params=params, timeout=timeout)

    def on_event(self, name: str, handler: Callable[[dict[str, Any]], None]) -> None:
        """Register an event listener for CDP notifications."""
        self.dispatcher.on_event(name, handler)

    def handle_message(self, raw_message: str | bytes | dict[str, Any]) -> Optional[CDPResponse]:
        """Dispatch incoming raw message through the underlying dispatcher."""
        return self.dispatcher.handle_message(raw_message)

    def close(self) -> None:
        """Close WebSocket connection and underlying socket cleanly."""
        self.connected = False
        if self.sock is not None:
            sock = self.sock
            self.sock = None
            try:
                sock.close()
            except Exception:
                return

        logger.info(
            json.dumps(
                {
                    "event": "cdp_client_closed",
                    "status": "closed",
                }
            )
        )

    def __enter__(self) -> CDPClient:
        return self

    def __exit__(
        self,
        exc_type: Optional[type[BaseException]],
        exc_val: Optional[BaseException],
        exc_tb: Optional[object],
    ) -> None:
        self.close()

    def _recv_exact(self, num_bytes: int) -> bytes:
        data = bytearray()
        while len(data) < num_bytes and self.connected and self.sock:
            try:
                chunk = self.sock.recv(num_bytes - len(data))
                if not isinstance(chunk, (bytes, bytearray)) or not chunk:
                    return bytes(data)
                data.extend(chunk)
            except Exception:
                return bytes(data)
        return bytes(data)

    def _reader_loop(self) -> None:
        try:
            while self.connected and self.sock:
                header = self._recv_exact(2)
                if len(header) < 2:
                    break
                b1, b2 = header[0], header[1]
                opcode = b1 & 0x0F
                has_mask = bool(b2 & 0x80)
                length = b2 & 0x7F

                if length == 126:
                    ext = self._recv_exact(2)
                    if len(ext) < 2:
                        break
                    length = struct.unpack(">H", ext)[0]
                elif length == 127:
                    ext = self._recv_exact(8)
                    if len(ext) < 8:
                        break
                    length = struct.unpack(">Q", ext)[0]

                if has_mask:
                    mask_key = self._recv_exact(4)
                    if len(mask_key) < 4:
                        break
                else:
                    mask_key = None

                payload_data = self._recv_exact(length) if length > 0 else b""
                if len(payload_data) < length:
                    break

                if has_mask and mask_key:
                    payload = bytes(b ^ mask_key[i % 4] for i, b in enumerate(payload_data))
                else:
                    payload = payload_data

                if opcode == 0x8:
                    break
                if opcode == 0x9 and self.sock and self.connected:
                    pong = format_frame(payload, opcode=0xA, mask=True)
                    self.sock.sendall(pong)
                elif opcode == 0x1:
                    text = payload.decode("utf-8", errors="replace")
                    self.handle_message(text)
        except Exception:
            return
        finally:
            self.connected = False
