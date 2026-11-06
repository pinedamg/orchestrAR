"""Production guard and safety validations for chrome-dev-runner.

Prevents unintended execution against production endpoints without explicit
confirmation or flags.
"""

from __future__ import annotations

import ipaddress
import logging
import socket
import sys
import urllib.parse
from typing import Callable, Optional

logger = logging.getLogger("chrome_dev_runner.guard")

PROD_GUARD_REJECTED: int = 43


class ProductionGuardError(Exception):
    """Raised when target URL violates production safety guard."""

    def __init__(self, message: str, exit_code: int = PROD_GUARD_REJECTED) -> None:
        super().__init__(message)
        self.exit_code: int = exit_code
        self.code: int = exit_code


def is_private_host(hostname_or_ip: str) -> bool:
    """Determine whether a hostname or IP address represents a private network target."""
    if not hostname_or_ip or not isinstance(hostname_or_ip, str):
        return False

    host = hostname_or_ip.strip().lower()
    if not host:
        return False

    if host == "localhost" or host == "::1" or host.endswith(".local"):
        return True

    # Check direct IP address
    try:
        ip = ipaddress.ip_address(host)
        return bool(ip.is_private or ip.is_loopback or ip.is_link_local)
    except ValueError:
        pass

    # Hostname resolution attempt
    try:
        resolved_ip_str = socket.gethostbyname(host)
        resolved_ip = ipaddress.ip_address(resolved_ip_str)
        return bool(resolved_ip.is_private or resolved_ip.is_loopback or resolved_ip.is_link_local)
    except (socket.gaierror, socket.error, OSError, ValueError):
        return False


def validate_target_url(
    url: str,
    allow_prod: bool = False,
    is_interactive: Optional[bool] = None,
    prompt_fn: Optional[Callable[[str], str]] = None,
) -> bool:
    """Validate target URL against production protection policies.

    Args:
        url: Target URL to evaluate.
        allow_prod: If True, permit production hosts with a warning.
        is_interactive: Explicit interactive flag, defaults to sys.stdin.isatty().
        prompt_fn: Optional custom prompt callable for confirmations.

    Returns:
        True if the target URL is permitted.

    Raises:
        ProductionGuardError: If URL is public/production and confirmation is denied or impossible.
    """
    if not url:
        raise ProductionGuardError("Target URL is empty or invalid.", exit_code=PROD_GUARD_REJECTED)

    parsed = urllib.parse.urlparse(url)
    hostname = parsed.hostname
    if not hostname:
        if "://" not in url:
            parsed = urllib.parse.urlparse(f"http://{url}")
            hostname = parsed.hostname
        if not hostname:
            hostname = ""

    if is_private_host(hostname):
        return True

    if allow_prod:
        logger.warning("Production URL permitted via allow_prod flag: %s", url)
        sys.stderr.write(f"WARNING: Production guard bypassed by allow_prod flag for {url}\n")
        return True

    interactive = is_interactive if is_interactive is not None else sys.stdin.isatty()
    if not interactive:
        raise ProductionGuardError(
            f"Production guard rejected URL '{url}': Target is not a private host and shell is non-interactive.",
            exit_code=PROD_GUARD_REJECTED,
        )

    ask = prompt_fn if prompt_fn is not None else input
    prompt_message = f"Target URL '{url}' points to a non-private host. Proceed anyway? [y/N]: "

    try:
        response = ask(prompt_message)
    except (KeyboardInterrupt, EOFError):
        raise ProductionGuardError(
            f"Production guard rejected URL '{url}': Confirmation aborted by user.",
            exit_code=PROD_GUARD_REJECTED,
        )

    if str(response).strip().lower() in ("y", "yes"):
        return True

    raise ProductionGuardError(
        f"Production guard rejected URL '{url}': Confirmation declined.",
        exit_code=PROD_GUARD_REJECTED,
    )
