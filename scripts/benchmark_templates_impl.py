"""Implementation templates for baseline and orchestrar personas."""

IMPL_BASELINE = '''"""Thread-safe Token Bucket Rate Limiter."""
from __future__ import annotations
import threading
import time
from typing import Optional


class TokenBucketRateLimiter:
    """Thread-safe Token Bucket Rate Limiter for burst and steady-state throttling."""

    def __init__(
        self,
        capacity: float,
        refill_rate: float,
        initial_tokens: Optional[float] = None,
        time_func: Optional[callable] = None,
    ) -> None:
        if capacity <= 0:
            raise ValueError(f"capacity must be positive, got {capacity}")
        if refill_rate <= 0:
            raise ValueError(f"refill_rate must be positive, got {refill_rate}")

        self._capacity = float(capacity)
        self._refill_rate = float(refill_rate)
        init_t = self._capacity if initial_tokens is None else float(initial_tokens)
        if init_t < 0 or init_t > self._capacity:
            raise ValueError(f"initial_tokens must be in [0, capacity], got {init_t}")

        self._tokens = init_t
        self._time_func = time_func or time.monotonic
        self._last_refill = self._time_func()
        self._lock = threading.Lock()
        self._condition = threading.Condition(self._lock)

    @property
    def capacity(self) -> float:
        return self._capacity

    @property
    def refill_rate(self) -> float:
        return self._refill_rate

    @property
    def available_tokens(self) -> float:
        with self._lock:
            self._replenish()
            return self._tokens

    def _replenish(self) -> None:
        now = self._time_func()
        elapsed = now - self._last_refill
        if elapsed > 0:
            self._tokens = min(self._capacity, self._tokens + elapsed * self._refill_rate)
            self._last_refill = now

    def try_acquire(self, tokens: float = 1.0) -> bool:
        if tokens <= 0:
            raise ValueError(f"tokens must be positive, got {tokens}")
        if tokens > self._capacity:
            return False

        with self._condition:
            self._replenish()
            if self._tokens >= tokens:
                self._tokens -= tokens
                return True
            return False

    def acquire(self, tokens: float = 1.0, timeout: Optional[float] = None) -> bool:
        if tokens <= 0:
            raise ValueError(f"tokens must be positive, got {tokens}")
        if tokens > self._capacity:
            return False

        deadline = None if timeout is None else self._time_func() + timeout
        with self._condition:
            while True:
                self._replenish()
                if self._tokens >= tokens:
                    self._tokens -= tokens
                    return True

                needed = tokens - self._tokens
                wait_time = needed / self._refill_rate
                if deadline is not None:
                    remaining = deadline - self._time_func()
                    if remaining <= 0:
                        return False
                    wait_time = min(wait_time, remaining)

                self._condition.wait(timeout=wait_time)

    def reset(self) -> None:
        with self._condition:
            self._tokens = self._capacity
            self._last_refill = self._time_func()
            self._condition.notify_all()
'''

IMPL_ORCHESTRAR = '''"""Production-grade, thread-safe Token Bucket Rate Limiter with structured telemetry."""
from __future__ import annotations
import logging
import threading
import time
from typing import Callable, Optional

logger = logging.getLogger("orchestrar.rate_limiter")


class TokenBucketRateLimiter:
    """Thread-safe Token Bucket Rate Limiter with sub-millisecond precision and telemetry."""

    def __init__(
        self,
        capacity: float,
        refill_rate: float,
        initial_tokens: Optional[float] = None,
        time_source: Optional[Callable[[], float]] = None,
    ) -> None:
        if capacity <= 0.0:
            raise ValueError(f"capacity must be strictly positive (> 0), got: {capacity}")
        if refill_rate <= 0.0:
            raise ValueError(f"refill_rate must be strictly positive (> 0), got: {refill_rate}")

        self._capacity: float = float(capacity)
        self._refill_rate: float = float(refill_rate)
        starting_tokens = self._capacity if initial_tokens is None else float(initial_tokens)
        if starting_tokens < 0.0 or starting_tokens > self._capacity:
            raise ValueError(f"initial_tokens must be within [0, {self._capacity}], got: {starting_tokens}")

        self._tokens: float = starting_tokens
        self._clock: Callable[[], float] = time_source or time.monotonic
        self._last_refill_ts: float = self._clock()
        self._lock = threading.Lock()
        self._condition = threading.Condition(self._lock)
        logger.debug('{"event": "rate_limiter_initialized", "capacity": %s, "refill_rate": %s}', self._capacity, self._refill_rate)

    @property
    def capacity(self) -> float:
        """Maximum token burst capacity."""
        return self._capacity

    @property
    def refill_rate(self) -> float:
        """Token replenishment rate per second."""
        return self._refill_rate

    @property
    def available_tokens(self) -> float:
        """Thread-safely inspect current available tokens after lazy replenishment."""
        with self._lock:
            self._replenish_tokens()
            return self._tokens

    def _replenish_tokens(self) -> None:
        now = self._clock()
        delta = now - self._last_refill_ts
        if delta > 0.0:
            generated = delta * self._refill_rate
            self._tokens = min(self._capacity, self._tokens + generated)
            self._last_refill_ts = now

    def try_acquire(self, tokens: float = 1.0) -> bool:
        """Non-blocking atomic token acquisition. Returns True if granted, False otherwise."""
        if tokens <= 0.0:
            raise ValueError(f"tokens must be strictly positive, got: {tokens}")
        if tokens > self._capacity:
            return False

        with self._condition:
            self._replenish_tokens()
            if self._tokens >= tokens:
                self._tokens -= tokens
                return True
            return False

    def acquire(self, tokens: float = 1.0, timeout: Optional[float] = None) -> bool:
        """Atomic blocking token acquisition with condition variable sleep and optional timeout."""
        if tokens <= 0.0:
            raise ValueError(f"tokens must be strictly positive, got: {tokens}")
        if tokens > self._capacity:
            return False

        deadline = None if timeout is None else self._clock() + timeout
        with self._condition:
            while True:
                self._replenish_tokens()
                if self._tokens >= tokens:
                    self._tokens -= tokens
                    return True
                if not self._wait_for_tokens(tokens, deadline):
                    return False

    def _wait_for_tokens(self, tokens: float, deadline: Optional[float]) -> bool:
        needed = tokens - self._tokens
        wait_interval = needed / self._refill_rate
        if deadline is not None:
            time_left = deadline - self._clock()
            if time_left <= 0.0:
                return False
            wait_interval = min(wait_interval, time_left)
        self._condition.wait(timeout=wait_interval)
        return True

    def reset(self) -> None:
        """Reset limiter back to maximum capacity and notify waiting threads."""
        with self._condition:
            self._tokens = self._capacity
            self._last_refill_ts = self._clock()
            self._condition.notify_all()
            logger.debug('{"event": "rate_limiter_reset", "capacity": %s}', self._capacity)
'''
