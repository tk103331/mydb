PRAGMA foreign_keys = ON;

CREATE TABLE IF NOT EXISTS products (
  id INTEGER PRIMARY KEY,
  name TEXT NOT NULL,
  category TEXT NOT NULL,
  price REAL NOT NULL,
  stock INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL
);
INSERT OR IGNORE INTO products (id, name, category, price, stock, created_at) VALUES
(1, 'Mechanical Keyboard', 'Peripherals', 69.90, 42, '2025-05-01 09:00:00'),
(2, 'USB-C Hub', 'Accessories', 39.50, 120, '2025-05-02 10:30:00'),
(3, '27-inch Monitor', 'Displays', 299.00, 18, '2025-05-03 11:15:00'),
(4, 'Wireless Mouse', 'Peripherals', 25.00, 85, '2025-05-04 14:20:00'),
(5, 'Standing Desk', 'Furniture', 459.00, 8, '2025-05-05 08:45:00'),
(6, 'Laptop Stand', 'Furniture', 45.00, 60, '2025-05-06 13:10:00'),
(7, 'Noise Cancelling Headphones', 'Audio', 199.00, 25, '2025-05-07 16:05:00'),
(8, 'External SSD 1TB', 'Storage', 119.00, 32, '2025-05-08 09:40:00');

CREATE TABLE IF NOT EXISTS audit_log (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  event_type TEXT NOT NULL,
  table_name TEXT NOT NULL,
  row_id INTEGER NOT NULL,
  message TEXT,
  created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE VIEW IF NOT EXISTS product_catalog AS
  SELECT id, name, category, price, stock FROM products WHERE stock > 0;

CREATE VIEW IF NOT EXISTS order_summary AS
  SELECT status, COUNT(*) AS order_count, SUM(amount) AS revenue
  FROM orders GROUP BY status;

DROP TRIGGER IF EXISTS trg_orders_audit;
CREATE TRIGGER trg_orders_audit AFTER INSERT ON orders
BEGIN
  INSERT INTO audit_log (event_type, table_name, row_id, message)
  VALUES ('INSERT', 'orders', NEW.id, 'order ' || NEW.product_name || ' amount=' || NEW.amount);
END;
