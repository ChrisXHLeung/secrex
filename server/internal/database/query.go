package database

import (
	"database/sql"
	"errors"
)

// Get runs a function in a transaction, like Tx, and returns its result.
func Get[T any](db *DB, run func(tx *sql.Tx) (T, error)) (T, error) {
	var result T
	err := db.Tx(func(tx *sql.Tx) error {
		var err error
		result, err = run(tx)
		return err
	})
	if err != nil {
		var none T
		return none, err
	}
	return result, nil
}

// Row reads the first row into these places and reports whether there is one.
func Row(tx *sql.Tx, places []any, query string, args ...any) (bool, error) {
	err := tx.QueryRow(query, args...).Scan(places...)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// Value reads one value and reports whether there is one.
func Value[T any](tx *sql.Tx, query string, args ...any) (T, bool, error) {
	var value T
	found, err := Row(tx, []any{&value}, query, args...)
	return value, found, err
}

// Count reads one number from a query that always has a row.
func Count(tx *sql.Tx, query string, args ...any) (int64, error) {
	value, _, err := Value[int64](tx, query, args...)
	return value, err
}

// Exists reports whether the query has a row.
func Exists(tx *sql.Tx, query string, args ...any) (bool, error) {
	_, found, err := Value[any](tx, query, args...)
	return found, err
}

// List reads all rows. The function returns where to put the columns of one.
func List[T any](tx *sql.Tx, places func(*T) []any, query string, args ...any) ([]T, error) {
	rows, err := tx.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []T
	for rows.Next() {
		var item T
		if err := rows.Scan(places(&item)...); err != nil {
			return nil, err
		}
		list = append(list, item)
	}
	return list, rows.Err()
}

// Change runs a statement and returns how many rows it changed.
func Change(tx *sql.Tx, query string, args ...any) (int64, error) {
	result, err := tx.Exec(query, args...)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

// Exec runs a statement.
func Exec(tx *sql.Tx, query string, args ...any) error {
	_, err := tx.Exec(query, args...)
	return err
}
