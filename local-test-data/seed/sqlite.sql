PRAGMA foreign_keys = ON;
DROP VIEW IF EXISTS active_users;
DROP TABLE IF EXISTS orders;
DROP TABLE IF EXISTS users;

CREATE TABLE users (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  name TEXT NOT NULL,
  email TEXT NOT NULL UNIQUE,
  age INTEGER,
  city TEXT,
  active INTEGER NOT NULL DEFAULT 1,
  created_at TEXT NOT NULL
);
CREATE TABLE orders (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  user_id INTEGER NOT NULL REFERENCES users(id),
  product_name TEXT NOT NULL,
  amount REAL NOT NULL,
  status TEXT NOT NULL,
  created_at TEXT NOT NULL
);
CREATE INDEX idx_users_city ON users(city);
CREATE INDEX idx_orders_user_id ON orders(user_id);

INSERT INTO users (id, name, email, age, city, active, created_at) VALUES
(1, 'Alice Chen', 'alice@example.com', 28, 'Shanghai', 1, '2025-01-15 09:30:00'),
(2, 'Bob Li', 'bob@example.com', 34, 'Beijing', 1, '2025-02-03 14:20:15'),
(3, 'Carol Wang', 'carol@example.com', 25, 'Shenzhen', 0, '2025-02-20 11:05:42'),
(4, 'David Zhang', 'david@example.com', 41, 'Hangzhou', 1, '2025-03-07 08:45:10'),
(5, 'Eva Liu', 'eva@example.com', 30, 'Chengdu', 1, '2025-03-18 16:30:00'),
(6, 'Frank Zhao', 'frank@example.com', 19, 'Wuhan', 0, '2025-04-02 13:12:33'),
(7, 'Grace Sun', 'grace@example.com', 36, 'Nanjing', 1, '2025-04-22 10:08:21'),
(8, 'Henry Zhou', 'henry@example.com', 45, 'Guangzhou', 1, '2025-05-05 07:55:00'),
(9, 'Iris Wu', 'iris@example.com', 27, 'Xiamen', 0, '2025-05-19 18:40:09'),
(10, 'Jack Zheng', 'jack@example.com', 38, 'Tianjin', 1, '2025-06-01 12:00:00');
INSERT INTO orders (id, user_id, product_name, amount, status, created_at) VALUES
(1, 1, 'Mechanical Keyboard', 69.90, 'paid', '2025-06-02 10:15:00'),
(2, 1, 'USB-C Hub', 39.50, 'paid', '2025-06-05 15:20:00'),
(3, 2, '27-inch Monitor', 299.00, 'shipped', '2025-06-07 09:10:00'),
(4, 3, 'Wireless Mouse', 25.00, 'pending', '2025-06-09 12:00:00'),
(5, 4, 'Standing Desk', 459.00, 'paid', '2025-06-11 14:45:00'),
(6, 4, 'Laptop Stand', 45.00, 'paid', '2025-06-11 14:50:00'),
(7, 5, 'Noise Cancelling Headphones', 199.00, 'shipped', '2025-06-13 17:30:00'),
(8, 6, 'Webcam 720p', 49.00, 'cancelled', '2025-06-15 11:15:00'),
(9, 7, 'External SSD 1TB', 119.00, 'paid', '2025-06-17 13:05:00'),
(10, 8, 'Ergonomic Chair', 329.00, 'shipped', '2025-06-19 08:25:00'),
(11, 8, 'Desk Lamp', 35.00, 'paid', '2025-06-19 08:30:00'),
(12, 9, 'Phone Case', 15.00, 'pending', '2025-06-21 19:40:00'),
(13, 10, 'Bluetooth Speaker', 79.00, 'paid', '2025-06-23 10:00:00'),
(14, 2, 'HDMI Cable', 12.50, 'paid', '2025-06-24 16:15:00'),
(15, 5, 'Power Bank 20000mAh', 59.00, 'shipped', '2025-06-26 09:55:00');

CREATE VIEW active_users AS
  SELECT id, name, email, city, created_at FROM users WHERE active = 1;
