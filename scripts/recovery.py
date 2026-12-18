"""Run against a private Compose deployment; temporarily stops services."""
import subprocess
from smoke import USER, balance, call, order, result, wait_for


def compose(*args):
    return subprocess.check_output(["docker", "compose", *args], text=True).strip()


def sql(database, query):
    return compose("exec", "-T", "postgres", "psql", "-U", "postgres", "-d", database,
                   "-v", "ON_ERROR_STOP=1", "-Atc", query)


def main():
    print("Customer:", USER)
    call("/accounts", {}, 201)
    call("/accounts/top-up", {"amount": 100000})
    try:
        compose("stop", "payments")
        call("/accounts/balance", status=503)
        oid = order(3000)
        wait_for(lambda: sql("orders", f"SELECT count(*) FROM outbox WHERE body->>'order_id'='{oid}'"),
                 lambda n: n == "0")
        assert call("/orders/" + oid)["status"] == "NEW"
        # The request is now in JetStream. It must survive a broker restart.
        compose("restart", "nats")
        compose("start", "payments")
        result(oid, "FINISHED")
        assert balance() == 97000
        print("OK: request retained with Payments offline and JetStream restarted")

        # Give each copy a fresh transport ID so broker deduplication cannot
        # mask a missing unique constraint on the business key.
        sql("orders", f"""INSERT INTO outbox(body)
            SELECT jsonb_build_object('order_id', id, 'user_id', user_id, 'amount', amount)
            FROM orders CROSS JOIN generate_series(1,10) WHERE id='{oid}'""")
        wait_for(lambda: sql("payments", f"SELECT count(*) FROM inbox WHERE order_id='{oid}'"),
                 lambda n: n == "11")
        assert sql("payments", f"SELECT count(*) FROM payments WHERE order_id='{oid}'") == "1"
        assert balance() == 97000
        print("OK: 11 distinct messages for one order, only one charge")

        compose("stop", "nats")
        oid = order(7000)
        assert call("/orders/" + oid)["status"] == "NEW"
        assert sql("orders", f"SELECT count(*) FROM outbox WHERE body->>'order_id'='{oid}'") == "1"
        compose("restart", "orders")
        compose("start", "nats")
        result(oid, "FINISHED")
        assert balance() == 90000
        print("OK: outbox survives broker outage and Orders restart")
    finally:
        compose("start", "nats", "orders", "payments")


if __name__ == "__main__":
    main()
