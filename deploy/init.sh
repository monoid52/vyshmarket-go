#!/bin/sh
set -eu
psql -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname postgres \
    -v orders_password="$ORDERS_PASSWORD" -v payments_password="$PAYMENTS_PASSWORD" <<'SQL'
CREATE ROLE orders LOGIN PASSWORD :'orders_password';
CREATE ROLE payments LOGIN PASSWORD :'payments_password';
CREATE DATABASE orders OWNER orders;
CREATE DATABASE payments OWNER payments;
REVOKE CONNECT ON DATABASE orders FROM PUBLIC;
REVOKE CONNECT ON DATABASE payments FROM PUBLIC;
SQL
