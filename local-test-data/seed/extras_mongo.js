const demo = db.getSiblingDB('mydb_demo');

const products = [
  {_id: 1, product_id: 1, name: 'Mechanical Keyboard', category: 'Peripherals', price: 69.90, stock: 42, tags: ['keyboard', 'office'], created_at: new Date('2025-05-01T09:00:00Z')},
  {_id: 2, product_id: 2, name: 'USB-C Hub', category: 'Accessories', price: 39.50, stock: 120, tags: ['usb', 'travel'], created_at: new Date('2025-05-02T10:30:00Z')},
  {_id: 3, product_id: 3, name: '27-inch Monitor', category: 'Displays', price: 299.00, stock: 18, tags: ['display', 'office'], created_at: new Date('2025-05-03T11:15:00Z')},
  {_id: 4, product_id: 4, name: 'Wireless Mouse', category: 'Peripherals', price: 25.00, stock: 85, tags: ['mouse', 'wireless'], created_at: new Date('2025-05-04T14:20:00Z')},
  {_id: 5, product_id: 5, name: 'Standing Desk', category: 'Furniture', price: 459.00, stock: 8, tags: ['desk', 'office'], created_at: new Date('2025-05-05T08:45:00Z')},
  {_id: 6, product_id: 6, name: 'Laptop Stand', category: 'Furniture', price: 45.00, stock: 60, tags: ['stand', 'desk'], created_at: new Date('2025-05-06T13:10:00Z')},
  {_id: 7, product_id: 7, name: 'Noise Cancelling Headphones', category: 'Audio', price: 199.00, stock: 25, tags: ['audio', 'wireless'], created_at: new Date('2025-05-07T16:05:00Z')},
  {_id: 8, product_id: 8, name: 'External SSD 1TB', category: 'Storage', price: 119.00, stock: 32, tags: ['ssd', 'storage'], created_at: new Date('2025-05-08T09:40:00Z')}
];
for (const p of products) {
  demo.products.replaceOne({_id: p._id}, p, {upsert: true});
}
demo.products.createIndex({category: 1}, {name: 'idx_products_category'});
demo.products.createIndex({product_id: 1}, {unique: true, name: 'uq_products_product_id'});

const reviews = [
  {_id: 1, product_id: 1, user_id: 1, rating: 5, comment: 'Great typing feel', created_at: new Date('2025-06-05T10:00:00Z')},
  {_id: 2, product_id: 1, user_id: 2, rating: 4, comment: 'Solid build', created_at: new Date('2025-06-06T11:30:00Z')},
  {_id: 3, product_id: 3, user_id: 3, rating: 5, comment: 'Sharp colors', created_at: new Date('2025-06-07T12:15:00Z')},
  {_id: 4, product_id: 4, user_id: 4, rating: 4, comment: 'Good battery', created_at: new Date('2025-06-08T13:45:00Z')},
  {_id: 5, product_id: 5, user_id: 5, rating: 5, comment: 'Very sturdy', created_at: new Date('2025-06-09T14:00:00Z')},
  {_id: 6, product_id: 7, user_id: 6, rating: 4, comment: 'Nice noise cancelling', created_at: new Date('2025-06-10T15:20:00Z')}
];
for (const r of reviews) {
  demo.reviews.replaceOne({_id: r._id}, r, {upsert: true});
}
demo.reviews.createIndex({product_id: 1}, {name: 'idx_reviews_product_id'});
demo.reviews.createIndex({rating: 1}, {name: 'idx_reviews_rating'});

print('MongoDB extras seeded:', demo.products.countDocuments(), 'products,', demo.reviews.countDocuments(), 'reviews');
