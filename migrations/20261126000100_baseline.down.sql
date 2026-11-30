BEGIN;

DROP TABLE audit_events;
DROP TABLE idempotency_keys;
DROP TABLE allocations;
DROP TABLE customer_product_usage;
DROP TABLE customer_resource_usage;
DROP TABLE product_quotas;
DROP TABLE resource_quotas;
DROP TABLE product_sales;
DROP TABLE products;
DROP TABLE resource_pools;
DROP TABLE customers;
DROP TABLE regions;

COMMIT;
