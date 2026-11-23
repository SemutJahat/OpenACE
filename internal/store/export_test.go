package store

// Migrations exposes the schema steps to the external tests.
var Migrations = migrations

// Count runs a SELECT COUNT(*) query for the external tests.
func (s *Store) Count(query string, args ...any) int {
	var n int
	if err := s.db.QueryRow(query, args...).Scan(&n); err != nil {
		panic(err)
	}
	return n
}

// ColumnTables returns the tables that have column col.
func (s *Store) ColumnTables(col string) []string {
	rows, err := s.db.Query(`SELECT m.name FROM sqlite_master m, pragma_table_info(m.name) c
		WHERE m.type='table' AND c.name=? ORDER BY m.name`, col)
	if err != nil {
		panic(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			panic(err)
		}
		out = append(out, n)
	}
	return out
}
