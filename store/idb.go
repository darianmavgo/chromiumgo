package store

import (
	"context"
	"database/sql"
	"errors"
)

// IDBStores returns the object store names for an origin + database name.
func (s *Store) IDBStores(ctx context.Context, origin, dbName string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT store_name FROM idb_stores WHERE origin = ? AND db_name = ? ORDER BY store_name`,
		origin, dbName)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out = append(out, name)
	}
	return out, rows.Err()
}

// IDBCreateStore creates (or updates metadata for) an IndexedDB object store.
func (s *Store) IDBCreateStore(ctx context.Context, origin, dbName, storeName, keyPath string, version int) error {
	if version <= 0 {
		version = 1
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO idb_stores (origin, db_name, store_name, key_path, version)
		 VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT(origin, db_name, store_name) DO UPDATE SET key_path = excluded.key_path, version = excluded.version`,
		origin, dbName, storeName, keyPath, version)
	return err
}

// IDBDeleteStore removes an object store and all its records.
func (s *Store) IDBDeleteStore(ctx context.Context, origin, dbName, storeName string) error {
	if _, err := s.db.ExecContext(ctx,
		`DELETE FROM idb_records WHERE origin = ? AND db_name = ? AND store_name = ?`,
		origin, dbName, storeName); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx,
		`DELETE FROM idb_stores WHERE origin = ? AND db_name = ? AND store_name = ?`,
		origin, dbName, storeName)
	return err
}

// IDBDeleteDB deletes an entire IndexedDB database for an origin.
func (s *Store) IDBDeleteDB(ctx context.Context, origin, dbName string) error {
	if _, err := s.db.ExecContext(ctx,
		`DELETE FROM idb_records WHERE origin = ? AND db_name = ?`, origin, dbName); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx,
		`DELETE FROM idb_stores WHERE origin = ? AND db_name = ?`, origin, dbName)
	return err
}

// IDBGet fetches a JSON-encoded value by key.
func (s *Store) IDBGet(ctx context.Context, origin, dbName, storeName, key string) (string, bool, error) {
	var val string
	err := s.db.QueryRowContext(ctx,
		`SELECT value_json FROM idb_records WHERE origin = ? AND db_name = ? AND store_name = ? AND rec_key = ?`,
		origin, dbName, storeName, key).Scan(&val)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return val, err == nil, err
}

// IDBPut upserts a JSON-encoded value into an object store.
func (s *Store) IDBPut(ctx context.Context, origin, dbName, storeName, key, valueJSON string) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO idb_records (origin, db_name, store_name, rec_key, value_json)
		 VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT(origin, db_name, store_name, rec_key) DO UPDATE SET value_json = excluded.value_json`,
		origin, dbName, storeName, key, valueJSON)
	return err
}

// IDBDelete removes a single record by key.
func (s *Store) IDBDelete(ctx context.Context, origin, dbName, storeName, key string) error {
	_, err := s.db.ExecContext(ctx,
		`DELETE FROM idb_records WHERE origin = ? AND db_name = ? AND store_name = ? AND rec_key = ?`,
		origin, dbName, storeName, key)
	return err
}

// IDBClear removes all records from an object store.
func (s *Store) IDBClear(ctx context.Context, origin, dbName, storeName string) error {
	_, err := s.db.ExecContext(ctx,
		`DELETE FROM idb_records WHERE origin = ? AND db_name = ? AND store_name = ?`,
		origin, dbName, storeName)
	return err
}

// IDBGetAll returns all JSON-encoded values in an object store.
func (s *Store) IDBGetAll(ctx context.Context, origin, dbName, storeName string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT value_json FROM idb_records WHERE origin = ? AND db_name = ? AND store_name = ? ORDER BY rec_key`,
		origin, dbName, storeName)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// IDBKeys returns all keys in an object store.
func (s *Store) IDBKeys(ctx context.Context, origin, dbName, storeName string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT rec_key FROM idb_records WHERE origin = ? AND db_name = ? AND store_name = ? ORDER BY rec_key`,
		origin, dbName, storeName)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}
