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

CREATE TABLE IF NOT EXISTS audit_log (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  event_type VARCHAR(40) NOT NULL,
  table_name VARCHAR(64) NOT NULL,
  row_id BIGINT NOT NULL,
  message VARCHAR(255) NULL,
  created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

DROP VIEW IF EXISTS product_catalog;
CREATE VIEW product_catalog AS
  SELECT id, name, category, price, stock FROM products WHERE stock > 0;

DROP VIEW IF EXISTS order_summary;
CREATE VIEW order_summary AS
  SELECT status, COUNT(*) AS order_count, SUM(amount) AS revenue
  FROM orders GROUP BY status;

DROP TRIGGER IF EXISTS trg_orders_audit;
DELIMITER //
CREATE TRIGGER trg_orders_audit AFTER INSERT ON orders FOR EACH ROW
BEGIN
  INSERT INTO audit_log (event_type, table_name, row_id, message)
  VALUES ('INSERT', 'orders', NEW.id, CONCAT('order ', NEW.product_name, ' amount=', NEW.amount));
END//
DELIMITER ;

DROP FUNCTION IF EXISTS fn_user_order_total;
DELIMITER //
CREATE FUNCTION fn_user_order_total(p_user_id BIGINT) RETURNS DECIMAL(12,2)
READS SQL DATA
BEGIN
  DECLARE total DECIMAL(12,2);
  SELECT COALESCE(SUM(amount), 0) INTO total FROM orders WHERE user_id = p_user_id;
  RETURN total;
END//
DELIMITER ;

DROP PROCEDURE IF EXISTS sp_user_stats;
DELIMITER //
CREATE PROCEDURE sp_user_stats(IN p_user_id BIGINT)
BEGIN
  SELECT u.id, u.name, u.city, COUNT(o.id) AS order_count, COALESCE(SUM(o.amount), 0) AS total_amount
  FROM users u
  LEFT JOIN orders o ON o.user_id = u.id
  WHERE u.id = p_user_id
  GROUP BY u.id, u.name, u.city;
END//
DELIMITER ;

DROP EVENT IF EXISTS ev_purge_audit;
DELIMITER //
CREATE EVENT ev_purge_audit
ON SCHEDULE EVERY 1 DAY
STARTS CURRENT_TIMESTAMP + INTERVAL 1 DAY
DISABLE
DO DELETE FROM audit_log WHERE created_at < NOW() - INTERVAL 30 DAY//
DELIMITER ;
