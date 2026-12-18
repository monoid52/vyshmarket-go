CREATE TABLE IF NOT EXISTS accounts (
    user_id text PRIMARY KEY,
    balance bigint NOT NULL DEFAULT 0 CHECK (balance BETWEEN 0 AND 1000000000000)
);

CREATE TABLE IF NOT EXISTS inbox (
    event_id text PRIMARY KEY,
    order_id uuid NOT NULL,
    received_at timestamptz NOT NULL DEFAULT now()
);

-- A row represents the final decision, including declined payments.
CREATE TABLE IF NOT EXISTS payments (
    order_id uuid PRIMARY KEY,
    user_id text NOT NULL,
    amount bigint NOT NULL CHECK (amount > 0),
    reason text NOT NULL DEFAULT '' CHECK (reason IN ('', 'NO_ACCOUNT', 'INSUFFICIENT_FUNDS')),
    created_at timestamptz NOT NULL DEFAULT now()
);
