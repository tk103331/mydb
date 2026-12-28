const demo = db.getSiblingDB('mydb_demo');
demo.users.drop();
demo.orders.drop();

const users = [
  {user_id: 1, name: 'Alice Chen', email: 'alice@example.com', age: 28, city: 'Shanghai', active: true, tags: ['vip', 'early-adopter'], address: {country: 'CN', city: 'Shanghai'}, created_at: new Date('2025-01-15T09:30:00Z')},
  {user_id: 2, name: 'Bob Li', email: 'bob@example.com', age: 34, city: 'Beijing', active: true, tags: ['b2b'], address: {country: 'CN', city: 'Beijing'}, created_at: new Date('2025-02-03T14:20:15Z')},
  {user_id: 3, name: 'Carol Wang', email: 'carol@example.com', age: 25, city: 'Shenzhen', active: false, tags: [], address: {country: 'CN', city: 'Shenzhen'}, created_at: new Date('2025-02-20T11:05:42Z')},
  {user_id: 4, name: 'David Zhang', email: 'david@example.com', age: 41, city: 'Hangzhou', active: true, tags: ['vip'], address: {country: 'CN', city: 'Hangzhou'}, created_at: new Date('2025-03-07T08:45:10Z')},
  {user_id: 5, name: 'Eva Liu', email: 'eva@example.com', age: 30, city: 'Chengdu', active: true, tags: ['mobile'], address: {country: 'CN', city: 'Chengdu'}, created_at: new Date('2025-03-18T16:30:00Z')},
  {user_id: 6, name: 'Frank Zhao', email: 'frank@example.com', age: 19, city: 'Wuhan', active: false, tags: ['student'], address: {country: 'CN', city: 'Wuhan'}, created_at: new Date('2025-04-02T13:12:33Z')},
  {user_id: 7, name: 'Grace Sun', email: 'grace@example.com', age: 36, city: 'Nanjing', active: true, tags: [], address: {country: 'CN', city: 'Nanjing'}, created_at: new Date('2025-04-22T10:08:21Z')},
  {user_id: 8, name: 'Henry Zhou', email: 'henry@example.com', age: 45, city: 'Guangzhou', active: true, tags: ['vip', 'enterprise'], address: {country: 'CN', city: 'Guangzhou'}, created_at: new Date('2025-05-05T07:55:00Z')},
  {user_id: 9, name: 'Iris Wu', email: 'iris@example.com', age: 27, city: 'Xiamen', active: false, tags: [], address: {country: 'CN', city: 'Xiamen'}, created_at: new Date('2025-05-19T18:40:09Z')},
  {user_id: 10, name: 'Jack Zheng', email: 'jack@example.com', age: 38, city: 'Tianjin', active: true, tags: ['b2b'], address: {country: 'CN', city: 'Tianjin'}, created_at: new Date('2025-06-01T12:00:00Z')}
];
const orders = [
  {order_id: 1, user_id: 1, product_name: 'Mechanical Keyboard', amount: 69.90, status: 'paid', created_at: new Date('2025-06-02T10:15:00Z')},
  {order_id: 2, user_id: 1, product_name: 'USB-C Hub', amount: 39.50, status: 'paid', created_at: new Date('2025-06-05T15:20:00Z')},
  {order_id: 3, user_id: 2, product_name: '27-inch Monitor', amount: 299.00, status: 'shipped', created_at: new Date('2025-06-07T09:10:00Z')},
  {order_id: 4, user_id: 3, product_name: 'Wireless Mouse', amount: 25.00, status: 'pending', created_at: new Date('2025-06-09T12:00:00Z')},
  {order_id: 5, user_id: 4, product_name: 'Standing Desk', amount: 459.00, status: 'paid', created_at: new Date('2025-06-11T14:45:00Z')},
  {order_id: 6, user_id: 4, product_name: 'Laptop Stand', amount: 45.00, status: 'paid', created_at: new Date('2025-06-11T14:50:00Z')},
  {order_id: 7, user_id: 5, product_name: 'Noise Cancelling Headphones', amount: 199.00, status: 'shipped', created_at: new Date('2025-06-13T17:30:00Z')},
  {order_id: 8, user_id: 6, product_name: 'Webcam 720p', amount: 49.00, status: 'cancelled', created_at: new Date('2025-06-15T11:15:00Z')},
  {order_id: 9, user_id: 7, product_name: 'External SSD 1TB', amount: 119.00, status: 'paid', created_at: new Date('2025-06-17T13:05:00Z')},
  {order_id: 10, user_id: 8, product_name: 'Ergonomic Chair', amount: 329.00, status: 'shipped', created_at: new Date('2025-06-19T08:25:00Z')},
  {order_id: 11, user_id: 8, product_name: 'Desk Lamp', amount: 35.00, status: 'paid', created_at: new Date('2025-06-19T08:30:00Z')},
  {order_id: 12, user_id: 9, product_name: 'Phone Case', amount: 15.00, status: 'pending', created_at: new Date('2025-06-21T19:40:00Z')},
  {order_id: 13, user_id: 10, product_name: 'Bluetooth Speaker', amount: 79.00, status: 'paid', created_at: new Date('2025-06-23T10:00:00Z')},
  {order_id: 14, user_id: 2, product_name: 'HDMI Cable', amount: 12.50, status: 'paid', created_at: new Date('2025-06-24T16:15:00Z')},
  {order_id: 15, user_id: 5, product_name: 'Power Bank 20000mAh', amount: 59.00, status: 'shipped', created_at: new Date('2025-06-26T09:55:00Z')}
];
demo.users.insertMany(users);
demo.orders.insertMany(orders);
demo.users.createIndex({email: 1}, {unique: true, name: 'uq_users_email'});
demo.users.createIndex({city: 1}, {name: 'idx_users_city'});
demo.users.createIndex({user_id: 1}, {unique: true, name: 'uq_users_user_id'});
demo.orders.createIndex({user_id: 1}, {name: 'idx_orders_user_id'});
demo.orders.createIndex({status: 1}, {name: 'idx_orders_status'});
print('MongoDB seeded:', demo.users.countDocuments(), 'users,', demo.orders.countDocuments(), 'orders');
