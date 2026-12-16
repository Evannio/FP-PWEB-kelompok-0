CREATE DATABASE IF NOT EXISTS db_library
  CHARACTER SET utf8mb4
  COLLATE utf8mb4_unicode_ci;
USE db_library;

CREATE TABLE IF NOT EXISTS users (
  id INT UNSIGNED NOT NULL AUTO_INCREMENT,
  username VARCHAR(50) NOT NULL,
  password VARCHAR(255) NOT NULL COMMENT 'bcrypt hash, bukan plaintext',
  role ENUM('admin', 'member', 'non_member') NOT NULL DEFAULT 'non_member',
  created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  UNIQUE KEY uq_users_username (username)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS categories (
  id INT UNSIGNED NOT NULL AUTO_INCREMENT,
  name VARCHAR(100) NOT NULL,
  rack_code VARCHAR(30) NOT NULL,
  PRIMARY KEY (id),
  UNIQUE KEY uq_categories_name (name),
  KEY idx_categories_rack_code (rack_code)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS books (
  id INT UNSIGNED NOT NULL AUTO_INCREMENT,
  isbn VARCHAR(30) NOT NULL DEFAULT '',
  title VARCHAR(200) NOT NULL,
  author VARCHAR(150) NOT NULL,
  publication_year SMALLINT UNSIGNED NOT NULL,
  synopsis TEXT NOT NULL,
  cover_url VARCHAR(1000) NOT NULL DEFAULT '',
  stock INT UNSIGNED NOT NULL DEFAULT 0,
  category_id INT UNSIGNED NOT NULL,
  PRIMARY KEY (id),
  KEY idx_books_title (title),
  KEY idx_books_author (author),
  KEY idx_books_isbn (isbn),
  KEY idx_books_category (category_id),
  CONSTRAINT fk_books_category
    FOREIGN KEY (category_id) REFERENCES categories(id)
    ON UPDATE CASCADE ON DELETE RESTRICT
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS loans (
  id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  user_id INT UNSIGNED NOT NULL,
  book_id INT UNSIGNED NOT NULL,
  loan_type ENUM('take_home', 'on_site') NOT NULL,
  borrowed_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  due_date DATE NULL,
  returned_at DATETIME NULL,
  cancelled_at DATETIME NULL,
  status ENUM('active', 'returned', 'cancelled') NOT NULL DEFAULT 'active',
  created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  KEY idx_loans_user_status (user_id, status),
  KEY idx_loans_book_status (book_id, status),
  KEY idx_loans_due_date (due_date),
  CONSTRAINT fk_loans_user
    FOREIGN KEY (user_id) REFERENCES users(id)
    ON UPDATE CASCADE ON DELETE RESTRICT,
  CONSTRAINT fk_loans_book
    FOREIGN KEY (book_id) REFERENCES books(id)
    ON UPDATE CASCADE ON DELETE RESTRICT,
  CONSTRAINT chk_loans_due_date
    CHECK (
      (loan_type = 'take_home' AND due_date IS NOT NULL)
      OR (loan_type = 'on_site' AND due_date IS NULL)
    )
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- example
INSERT IGNORE INTO categories (name, rack_code) VALUES
  ('Fiksi', 'F-01'),
  ('Nonfiksi', 'NF-01'),
  ('Teknologi', 'T-01'),
  ('Pendidikan', 'P-01');

