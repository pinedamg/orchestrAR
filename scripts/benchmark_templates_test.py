"""Test suite template for Token Bucket Rate Limiter benchmark."""

TEST_SUITE_CODE = '''"""Comprehensive unit test suite for Token Bucket Rate Limiter."""
import concurrent.futures
import threading
import time
import pytest
from rate_limiter import TokenBucketRateLimiter


def test_initial_burst_capacity():
    limiter = TokenBucketRateLimiter(capacity=10.0, refill_rate=2.0)
    assert limiter.capacity == 10.0
    assert limiter.refill_rate == 2.0
    assert limiter.available_tokens == 10.0

    for _ in range(10):
        assert limiter.try_acquire(1.0) is True

    assert limiter.available_tokens == pytest.approx(0.0, abs=1e-3)
    assert limiter.try_acquire(1.0) is False


def test_steady_state_refill():
    limiter = TokenBucketRateLimiter(capacity=5.0, refill_rate=10.0)
    assert limiter.try_acquire(5.0) is True
    assert limiter.available_tokens == pytest.approx(0.0, abs=1e-3)

    time.sleep(0.22)
    tokens = limiter.available_tokens
    assert 1.9 <= tokens <= 3.0
    assert limiter.try_acquire(2.0) is True


def test_fractional_token_refill_and_acquisition():
    limiter = TokenBucketRateLimiter(capacity=3.0, refill_rate=1.0)
    assert limiter.try_acquire(0.5) is True
    assert limiter.available_tokens == pytest.approx(2.5, abs=0.1)

    assert limiter.try_acquire(1.25) is True
    assert limiter.available_tokens == pytest.approx(1.25, abs=0.1)

    assert limiter.try_acquire(2.0) is False


def test_acquire_blocking_with_timeout():
    limiter = TokenBucketRateLimiter(capacity=1.0, refill_rate=5.0)
    assert limiter.try_acquire(1.0) is True

    # 1 token needs 0.2s to refill. With 0.05s timeout, acquire should fail.
    t0 = time.monotonic()
    assert limiter.acquire(tokens=1.0, timeout=0.05) is False
    assert time.monotonic() - t0 >= 0.04

    # Drain any partial tokens refilled during the failed acquire
    limiter.try_acquire(limiter.available_tokens)

    # Now starting from 0 tokens, acquiring 1 token requires 0.2s
    t0 = time.monotonic()
    assert limiter.acquire(tokens=1.0, timeout=0.35) is True
    assert time.monotonic() - t0 >= 0.15


def test_concurrent_multithreaded_contention():
    capacity = 40.0
    limiter = TokenBucketRateLimiter(capacity=capacity, refill_rate=0.0001)

    successful_acquisitions = 0
    lock = threading.Lock()

    def worker():
        nonlocal successful_acquisitions
        for _ in range(10):
            if limiter.try_acquire(1.0):
                with lock:
                    successful_acquisitions += 1

    threads = [threading.Thread(target=worker) for _ in range(10)]
    for t in threads:
        t.start()
    for t in threads:
        t.join()

    assert successful_acquisitions == 40
    assert limiter.available_tokens == pytest.approx(0.0, abs=0.01)


def test_concurrent_blocking_acquire():
    limiter = TokenBucketRateLimiter(capacity=2.0, refill_rate=20.0)
    results = []

    def task():
        acquired = limiter.acquire(tokens=1.0, timeout=1.0)
        results.append(acquired)

    with concurrent.futures.ThreadPoolExecutor(max_workers=6) as executor:
        futures = [executor.submit(task) for _ in range(6)]
        for f in concurrent.futures.as_completed(futures):
            f.result()

    assert len(results) == 6
    assert all(results)


def test_validation_and_boundary_conditions():
    with pytest.raises(ValueError, match=r"(?i)capacity"):
        TokenBucketRateLimiter(capacity=0, refill_rate=1.0)
    with pytest.raises(ValueError, match=r"(?i)refill_rate"):
        TokenBucketRateLimiter(capacity=10, refill_rate=-1.0)
    with pytest.raises(ValueError, match=r"(?i)initial_tokens"):
        TokenBucketRateLimiter(capacity=10, refill_rate=1.0, initial_tokens=15)

    limiter = TokenBucketRateLimiter(capacity=5.0, refill_rate=1.0)
    with pytest.raises(ValueError, match=r"(?i)tokens"):
        limiter.try_acquire(-1)
    with pytest.raises(ValueError, match=r"(?i)tokens"):
        limiter.acquire(0)

    assert limiter.try_acquire(10.0) is False
    assert limiter.acquire(10.0, timeout=0.1) is False


def test_capacity_ceiling():
    limiter = TokenBucketRateLimiter(capacity=5.0, refill_rate=100.0)
    time.sleep(0.05)
    assert limiter.available_tokens <= 5.0
    assert limiter.available_tokens == pytest.approx(5.0, abs=1e-3)


def test_reset():
    limiter = TokenBucketRateLimiter(capacity=5.0, refill_rate=1.0)
    assert limiter.try_acquire(5.0) is True
    assert limiter.available_tokens == pytest.approx(0.0, abs=0.05)

    limiter.reset()
    assert limiter.available_tokens == pytest.approx(5.0, abs=1e-3)
'''
