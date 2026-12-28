package database

import (
	"context"
	"fmt"
	"strings"
)

// firebirdColumnType maps Firebird RDB$FIELDS metadata to a readable SQL type.
func firebirdColumnType(fieldType, subType, length, scale, precision, charLen int) string {
	if (fieldType == 7 || fieldType == 8 || fieldType == 16) && (subType == 1 || subType == 2) {
		p := precision
		if p == 0 {
			switch fieldType {
			case 7:
				p = 4
			case 8:
				p = 9
			default:
				p = 18
			}
		}
		name := "NUMERIC"
		if subType == 2 {
			name = "DECIMAL"
		}
		decimals := -scale
		if decimals > 0 {
			return fmt.Sprintf("%s(%d,%d)", name, p, decimals)
		}
		return fmt.Sprintf("%s(%d)", name, p)
	}
	switch fieldType {
	case 7:
		return "SMALLINT"
	case 8:
		return "INTEGER"
	case 10:
		return "FLOAT"
	case 12:
		return "DATE"
	case 13:
		return "TIME"
	case 14:
		if charLen > 0 {
			return fmt.Sprintf("CHAR(%d)", charLen)
		}
		return fmt.Sprintf("CHAR(%d)", length)
	case 16:
		return "BIGINT"
	case 23:
		return "BOOLEAN"
	case 27:
		return "DOUBLE PRECISION"
	case 35:
		return "TIMESTAMP"
	case 37:
		if charLen > 0 {
			return fmt.Sprintf("VARCHAR(%d)", charLen)
		}
		return fmt.Sprintf("VARCHAR(%d)", length)
	case 261:
		if subType == 1 {
			return "BLOB SUB_TYPE TEXT"
		}
		return "BLOB"
	default:
		return fmt.Sprintf("VARCHAR(%d)", length)
	}
}

func buildFirebirdDDL(t *Table) string {
	var b strings.Builder
	fmt.Fprintf(&b, "CREATE TABLE %s (\n", Firebird.QuoteQualified(t.Namespace, t.Name))
	var lines []string
	for _, c := range t.Columns {
		line := "  " + Firebird.QuoteIdent(c.Name) + " " + c.Type
		if strings.TrimSpace(c.Default) != "" {
			line += " DEFAULT " + strings.TrimSpace(c.Default)
		}
		if !c.Nullable {
			line += " NOT NULL"
		}
		lines = append(lines, line)
	}
	if len(t.PrimaryKey) > 0 {
		quoted := make([]string, len(t.PrimaryKey))
		for i, k := range t.PrimaryKey {
			quoted[i] = Firebird.QuoteIdent(k)
		}
		lines = append(lines, "  PRIMARY KEY ("+strings.Join(quoted, ", ")+")")
	}
	b.WriteString(strings.Join(lines, ",\n"))
	b.WriteString("\n);")
	return b.String()
}

// inspectFirebird reads tables, views, columns and primary keys from the
// Firebird RDB$ system tables. Firebird databases have a single unnamed
// namespace exposed as "main".
func (s *Session) inspectFirebird(ctx context.Context) ([]Namespace, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT TRIM(RDB$RELATION_NAME), CAST(COALESCE(RDB$VIEW_SOURCE, '') AS VARCHAR(8192))
		FROM RDB$RELATIONS
		WHERE COALESCE(RDB$SYSTEM_FLAG, 0) = 0
		ORDER BY RDB$RELATION_NAME`)
	if err != nil {
		return nil, err
	}
	var order []*Table
	tables := map[string]*Table{}
	for rows.Next() {
		var name, viewSource string
		if err := rows.Scan(&name, &viewSource); err != nil {
			rows.Close()
			return nil, err
		}
		t := &Table{Namespace: "main", Name: name, IsView: strings.TrimSpace(viewSource) != ""}
		if t.IsView {
			t.DDL = "CREATE VIEW " + Firebird.QuoteQualified("main", name) + " AS\n" + strings.TrimSpace(viewSource)
		}
		tables[name] = t
		order = append(order, t)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	crows, err := s.db.QueryContext(ctx, `SELECT TRIM(rf.RDB$RELATION_NAME), TRIM(rf.RDB$FIELD_NAME),
		f.RDB$FIELD_TYPE, COALESCE(f.RDB$FIELD_SUB_TYPE, 0),
		COALESCE(f.RDB$FIELD_LENGTH, 0), COALESCE(f.RDB$FIELD_SCALE, 0),
		COALESCE(f.RDB$FIELD_PRECISION, 0), COALESCE(f.RDB$CHARACTER_LENGTH, 0),
		COALESCE(rf.RDB$NULL_FLAG, 0), CAST(COALESCE(rf.RDB$DEFAULT_SOURCE, '') AS VARCHAR(4096)),
		COALESCE(rf.RDB$FIELD_POSITION, 0)
		FROM RDB$RELATION_FIELDS rf
		JOIN RDB$FIELDS f ON f.RDB$FIELD_NAME = rf.RDB$FIELD_SOURCE
		WHERE COALESCE(rf.RDB$SYSTEM_FLAG, 0) = 0
		ORDER BY rf.RDB$RELATION_NAME, rf.RDB$FIELD_POSITION`)
	if err != nil {
		return nil, err
	}
	for crows.Next() {
		var rel, name, rawDefault string
		var fieldType, subType, length, scale, precision, charLen, nullFlag, pos int
		if err := crows.Scan(&rel, &name, &fieldType, &subType, &length, &scale, &precision, &charLen, &nullFlag, &rawDefault, &pos); err != nil {
			crows.Close()
			return nil, err
		}
		t := tables[rel]
		if t == nil {
			continue
		}
		def := strings.TrimSpace(rawDefault)
		if strings.HasPrefix(strings.ToUpper(def), "DEFAULT ") {
			def = strings.TrimSpace(def[len("DEFAULT "):])
		}
		t.Columns = append(t.Columns, Column{
			Name: name, Type: firebirdColumnType(fieldType, subType, length, scale, precision, charLen),
			Nullable: nullFlag == 0, Default: def, HasDefault: def != "", Position: pos + 1,
		})
	}
	if err := crows.Err(); err != nil {
		crows.Close()
		return nil, err
	}
	crows.Close()

	if prows, err := s.db.QueryContext(ctx, `SELECT TRIM(rc.RDB$RELATION_NAME), TRIM(ise.RDB$FIELD_NAME)
		FROM RDB$RELATION_CONSTRAINTS rc
		JOIN RDB$INDEX_SEGMENTS ise ON ise.RDB$INDEX_NAME = rc.RDB$INDEX_NAME
		WHERE TRIM(rc.RDB$CONSTRAINT_TYPE) = 'PRIMARY KEY'
		ORDER BY rc.RDB$RELATION_NAME, ise.RDB$POSITION`); err == nil {
		for prows.Next() {
			var rel, col string
			if prows.Scan(&rel, &col) == nil {
				if t := tables[rel]; t != nil {
					t.PrimaryKey = append(t.PrimaryKey, col)
					if c, _ := t.Column(col); c != nil {
						c.PrimaryKey, c.Nullable = true, false
					}
				}
			}
		}
		prows.Close()
	}
	for _, t := range order {
		if !t.IsView {
			t.DDL = buildFirebirdDDL(t)
		}
	}
	return []Namespace{{Name: "main", Tables: order}}, nil
}
