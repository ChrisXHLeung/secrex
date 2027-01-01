// Command dbprobe runs SQL in the encrypted database of a server. It is for the tests in CI only, and never released.
//
//	dbprobe DATABASE
//
// The key is in DB_ENCRYPTION_KEY. Each line of the input is {"sql": "...", "args": [...]}, and each line of the output has the
// rows as {"rows": [{"column": value}]}, or {"error": "SQLITE_BUSY"}. A BLOB is {"hex": "..."}, in both directions.
package main

import (
	"bufio"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/ChrisXHLeung/secrex/server/internal/database"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	if len(os.Args) != 2 {
		return errors.New("usage: dbprobe DATABASE")
	}
	key, err := database.ParseKey(os.Getenv("DB_ENCRYPTION_KEY"))
	if err != nil {
		return err
	}
	pool, err := database.Connect(os.Args[1], key)
	if err != nil {
		return err
	}
	defer pool.Close()
	lines := bufio.NewScanner(os.Stdin)
	lines.Buffer(nil, 16<<20)
	output := json.NewEncoder(os.Stdout)
	for lines.Scan() {
		var query struct {
			SQL  string
			Args []any
		}
		if err := json.Unmarshal(lines.Bytes(), &query); err != nil {
			return err
		}
		for i, arg := range query.Args {
			switch arg := arg.(type) {
			case float64:
				query.Args[i] = int64(arg)
			case map[string]any:
				text, _ := arg["hex"].(string)
				if query.Args[i], err = hex.DecodeString(text); err != nil {
					return err
				}
			}
		}
		rows, err := selectRows(pool, query.SQL, query.Args)
		answer := map[string]any{"rows": rows}
		if err != nil {
			answer = map[string]any{"error": database.ErrorName(err)}
		}
		if err := output.Encode(answer); err != nil {
			return err
		}
	}
	return lines.Err()
}

func selectRows(pool *sql.DB, query string, args []any) ([]map[string]any, error) {
	rows, err := pool.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	list := []map[string]any{}
	for rows.Next() {
		values := make([]any, len(columns))
		places := make([]any, len(columns))
		for i := range values {
			places[i] = &values[i]
		}
		if err := rows.Scan(places...); err != nil {
			return nil, err
		}
		row := map[string]any{}
		for i, name := range columns {
			if data, ok := values[i].([]byte); ok {
				values[i] = map[string]string{"hex": hex.EncodeToString(data)}
			}
			row[name] = values[i]
		}
		list = append(list, row)
	}
	return list, rows.Err()
}
