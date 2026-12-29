USE mydb_demo;
CREATE TABLE IF NOT EXISTS products (
  id BIGINT NOT NULL PRIMARY KEY,
  name VARCHAR(160) NOT NULL,
  category VARCHAR(80) NOT NULL,
  price DECIMAL(10,2) NOT NULL,
  stock INT NOT NULL DEFAULT 0,
  created_at DATETIME NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
INSERT IGNORE INTO products (id, name, category, price, stock, created_at) VALUES
(1, 'Mechanical Keyboard', 'Peripherals', 69.90, 42, '2025-05-01 09:00:00'),
(2, 'USB-C Hub', 'Accessories', 39.50, 120, '2025-05-02 10:30:00'),
(3, '27-inch Monitor', 'Displays', 299.00, 18, '2025-05-03 11:15:00'),
(4, 'Wireless Mouse', 'Peripherals', 25.00, 85, '2025-05-04 14:20:00'),
(5, 'Standing Desk', 'Furniture', 459.00, 8, '2025-05-05 08:45:00'),
(6, 'Laptop Stand', 'Furniture', 45.00, 60, '2025-05-06 13:10:00'),
(7, 'Noise Cancelling Headphones', 'Audio', 199.00, 25, '2025-05-07 16:05:00'),
(8, 'External SSD 1TB', 'Storage', 119.00, 32, '2025-05-08 09:40:00');
CREATE OR REPLACE VIEW product_catalog AS SELECT id, name, category, price, stock FROM products WHERE stock > 0;
CREATE OR REPLACE VIEW order_summary AS SELECT status, COUNT(*) AS order_count, SUM(amount) AS revenue FROM orders GROUP BY status;
