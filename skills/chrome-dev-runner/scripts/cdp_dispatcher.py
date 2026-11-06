"""Synchronous JSON-RPC command dispatcher and event subscription for CDP."""

from __future__ import annotations

import json
import logging
import threading
from typing import Any, Callable, Optional

try:
    from .cdp_command import CDPCommand
    from .cdp_response import CDPResponse
except ImportError:
    from cdp_command import CDPCommand  # type: ignore
    from cdp_response import CDPResponse  # type: ignore

logger = logging.getLogger("chrome_dev_runner.cdp_dispatcher")


class CDPDispatcher:
    """Manages command ID sequencing, synchronous wait queues, and event dispatch."""

    def __init__(self, transport: Optional[Callable[[bytes], None]] = None) -> None:
        self.transport = transport
        self._next_id = 1
        self._id_lock = threading.Lock()
        self._pending: dict[int, tuple[threading.Event, list[CDPResponse]]] = {}
        self._event_handlers: dict[str, list[Callable[[dict[str, Any]], None]]] = {}

    def create_command(self, method: str, params: Optional[dict[str, Any]] = None) -> CDPCommand:
        """Create and register a numbered CDP command for response correlation."""
        with self._id_lock:
            cmd_id = self._next_id
            self._next_id += 1

        event = threading.Event()
        self._pending[cmd_id] = (event, [])
        return CDPCommand(id=cmd_id, method=method, params=params if params is not None else {})

    def wait_for_response(self, cmd_id: int, timeout: float = 30.0) -> CDPResponse:
        """Synchronously wait for matching response by command ID."""
        slot = self._pending.get(cmd_id)
        if not slot:
            raise ValueError(f"No command registered with id {cmd_id}")

        event, holder = slot
        signaled = event.wait(timeout=timeout)
        self._pending.pop(cmd_id, None)

        if not signaled or not holder:
            raise TimeoutError(f"Timed out waiting for response to command {cmd_id}")

        return holder[0]

    def send_command(
        self,
        method: str,
        params: Optional[dict[str, Any]] = None,
        timeout: float = 30.0,
    ) -> CDPResponse:
        """Create command, optionally transmit via transport, and wait for correlated response."""
        cmd = self.create_command(method, params)
        if self.transport:
            payload = json.dumps({"id": cmd.id, "method": cmd.method, "params": cmd.params})
            self.transport(payload.encode("utf-8"))
        return self.wait_for_response(cmd.id, timeout=timeout)

    def on_event(self, event_name: str, callback: Callable[[dict[str, Any]], None]) -> None:
        """Register listener for CDP domain events (e.g. Runtime.consoleAPICalled)."""
        if event_name not in self._event_handlers:
            self._event_handlers[event_name] = []
        self._event_handlers[event_name].append(callback)

    def handle_message(self, raw_message: str | bytes | dict[str, Any]) -> Optional[CDPResponse]:
        """Dispatch incoming JSON-RPC message to waiting command or event listeners."""
        if isinstance(raw_message, (bytes, bytearray)):
            raw_message = raw_message.decode("utf-8", errors="replace")
        if isinstance(raw_message, str):
            try:
                data = json.loads(raw_message)
            except json.JSONDecodeError:
                return None
        else:
            data = raw_message

        if not isinstance(data, dict):
            return None

        # Correlate command response by 'id'
        if "id" in data:
            cmd_id = data["id"]
            resp = CDPResponse(
                id=cmd_id,
                result=data.get("result"),
                error=data.get("error"),
            )
            slot = self._pending.get(cmd_id)
            if slot:
                slot[1].append(resp)
                slot[0].set()
            return resp

        # Dispatch domain event by 'method'
        method = data.get("method")
        if method and method in self._event_handlers:
            params = data.get("params", {})
            for handler in self._event_handlers[method]:
                try:
                    handler(params)
                except Exception:
                    continue

        return None
