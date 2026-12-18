"""Public API tests. Each run creates a new demo customer."""
from concurrent.futures import ThreadPoolExecutor
import json
import os
import time
import urllib.error
import urllib.request
import uuid


BASE = os.getenv("BASE", "http://127.0.0.1:8080").rstrip("/")
USER = "test-" + uuid.uuid4().hex[:12]


def call(path, data=None, status=200, user=USER):
    req = urllib.request.Request(
        BASE + path, headers={"X-User-ID": user, "Content-Type": "application/json"},
        data=None if data is None else json.dumps(data).encode())
    try:
        response = urllib.request.urlopen(req, timeout=12)
    except urllib.error.HTTPError as e:
        response = e
    with response:
        body = response.read()
        assert response.status == status, (path, response.status, body)
        return json.loads(body)


def order(amount, user=USER):
    row = call("/orders", {"description": "Тест КПО", "amount": amount}, 202, user)
    assert row["status"] == "NEW" and row["user_id"] == user, row
    return row["id"]


def wait_for(get, ready, seconds=45):
    deadline = time.monotonic() + seconds
    while True:
        value = get()
        if ready(value):
            return value
        if time.monotonic() > deadline:
            raise AssertionError(("timeout", value))
        time.sleep(0.2)


def result(oid, status, reason=None):
    row = wait_for(lambda: call("/orders/" + oid), lambda o: o["status"] != "NEW")
    assert (row["status"], row.get("reason")) == (status, reason), row


def balance():
    return call("/accounts/balance")["balance"]


def main():
    print("Customer:", USER)
    call("/orders", status=400, user="")
    call("/accounts/balance", status=404)
    call("/accounts/top-up", {"amount": 500}, 404)
    result(order(50), "CANCELLED", "NO_ACCOUNT")
    call("/accounts", {}, 201)
    call("/accounts", {}, 409)
    for invalid in (0, -1, 0.5, 1_000_000_001):
        call("/accounts/top-up", {"amount": invalid}, 400)
        call("/orders", {"description": "X", "amount": invalid}, 400)
    call("/orders", {"amount": 1, "description": "  "}, 400)
    assert call("/accounts/top-up", {"amount": 100000})["balance"] == 100000
    oid = order(30000)
    result(oid, "FINISHED")
    result(order(70001), "CANCELLED", "INSUFFICIENT_FUNDS")
    assert balance() == 70000
    call("/orders/" + oid, status=404, user=USER + "-other")
    assert call("/orders", user=USER + "-other") == []
    print("OK: validation, ownership, successful purchase and both refusal reasons")

    with ThreadPoolExecutor(12) as pool:
        list(pool.map(lambda _: call("/accounts/top-up", {"amount": 1000}), range(30)))
        assert balance() == 100000
        ids = set(pool.map(lambda _: order(10000), range(100)))
    assert len(ids) == 100
    rows = wait_for(lambda: call("/orders?limit=200"),
                    lambda rows: all(row["status"] != "NEW" for row in rows))
    assert len(rows) == 103
    batch = [o for o in rows if o["id"] in ids]
    assert len(batch) == 100
    assert sum(o["status"] == "FINISHED" for o in batch) == 10
    assert sum(o.get("reason") == "INSUFFICIENT_FUNDS" for o in batch) == 90
    assert balance() == 0
    assert rows[100:] == call("/orders?limit=3&offset=100")
    print("OK: 30 parallel deposits, 100 orders (10 paid, 90 cancelled), balance 0")


if __name__ == "__main__":
    main()
