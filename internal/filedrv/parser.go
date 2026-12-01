package filedrv

import (
	"strconv"
	"strings"
)

// token normalizes a SQL statement into words, quoted identifiers and
// placeholders while lower-casing bare keywords.
func tokenize(sqlText string) []string {
	var tokens []string
	var sb strings.Builder
	flush := func() {
		if sb.Len() > 0 {
			tokens = append(tokens, sb.String())
			sb.Reset()
		}
	}
	for i := 0; i < len(sqlText); i++ {
		ch := sqlText[i]
		switch {
		case ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' || ch == ',':
			flush()
		case ch == '(' || ch == ')' || ch == ';':
			flush()
			tokens = append(tokens, string(ch))
		case ch == '\'':
			i++
			start := i
			for i < len(sqlText) && sqlText[i] != '\'' {
				i++
			}
			tokens = append(tokens, "'"+sqlText[start:i])
		case ch == '?':
			flush()
			tokens = append(tokens, "?")
		default:
			sb.WriteByte(ch)
		}
	}
	flush()

	for i, tok := range tokens {
		if strings.HasPrefix(tok, "'") {
			continue
		}
		tokens[i] = strings.ToLower(tok)
	}
	return tokens
}

type createStmt struct {
	table   string
	pk      string
	autoInc bool
	columns []string
}

type insertStmt struct {
	table   string
	columns []string
	values  []int // placeholder indexes into args, or -1 for literal
}

type updateStmt struct {
	table string
	set   []setClause
	where []whereClause
}

type deleteStmt struct {
	table string
	where []whereClause
}

type selectStmt struct {
	table     string
	columns   []string
	where     []whereClause
	orderCol  string
	orderDesc bool
}

type setClause struct {
	column string
	arg    int
}

type whereClause struct {
	column string
	arg    int
}

func parseCreate(tokens []string) (*createStmt, error) {
	// create table name ( col type [primary key autoincrement] , ... )
	if len(tokens) < 5 || tokens[0] != "create" || tokens[1] != "table" {
		return nil, errSQL("expected CREATE TABLE")
	}
	stmt := &createStmt{table: tokens[2]}
	if tokens[3] != "(" {
		return nil, errSQL("missing column list")
	}
	i := 4
	for i < len(tokens) {
		if tokens[i] == ")" {
			break
		}
		col := tokens[i]
		i++
		// skip type and modifiers until comma or closing paren.
		auto := false
		pk := false
		for i < len(tokens) && tokens[i] != "," && tokens[i] != ")" {
			switch tokens[i] {
			case "primary":
				pk = true
			case "autoincrement":
				auto = true
			}
			i++
		}
		stmt.columns = append(stmt.columns, col)
		if pk {
			stmt.pk = col
			stmt.autoInc = auto
		}
		if i < len(tokens) && tokens[i] == "," {
			i++
		}
	}
	if stmt.pk == "" {
		stmt.pk = stmt.columns[0]
	}
	return stmt, nil
}

func parseInsert(tokens []string) (*insertStmt, error) {
	// insert into name ( cols ) values ( ? , ... )
	if len(tokens) < 4 || tokens[0] != "insert" || tokens[1] != "into" {
		return nil, errSQL("expected INSERT INTO")
	}
	stmt := &insertStmt{table: tokens[2]}
	i := 3
	if tokens[i] != "(" {
		return nil, errSQL("missing column list")
	}
	i++
	for tokens[i] != ")" {
		stmt.columns = append(stmt.columns, tokens[i])
		i++
	}
	i++ // skip )
	if i+1 >= len(tokens) || tokens[i] != "values" || tokens[i+1] != "(" {
		return nil, errSQL("expected VALUES (")
	}
	i += 2
	arg := 0
	for tokens[i] != ")" {
		if tokens[i] == "?" {
			stmt.values = append(stmt.values, arg)
			arg++
		} else {
			return nil, errSQL("only ? placeholders are supported in VALUES")
		}
		i++
		if i < len(tokens) && tokens[i] == "," {
			i++
		}
	}
	return stmt, nil
}

func parseUpdate(tokens []string) (*updateStmt, error) {
	// update name set col = ? , ... where col = ? [and ...]
	if len(tokens) < 4 || tokens[0] != "update" {
		return nil, errSQL("expected UPDATE")
	}
	stmt := &updateStmt{table: tokens[1]}
	i := 2
	if tokens[i] != "set" {
		return nil, errSQL("expected SET")
	}
	i++
	arg := 0
	for i < len(tokens) && tokens[i] != "where" {
		col := tokens[i]
		if tokens[i+1] != "=" {
			return nil, errSQL("expected = in SET")
		}
		if tokens[i+2] != "?" {
			return nil, errSQL("only placeholder assignments are supported")
		}
		stmt.set = append(stmt.set, setClause{column: col, arg: arg})
		arg++
		i += 3
		if i < len(tokens) && tokens[i] == "," {
			i++
		}
	}
	where, used, err := parseWhere(tokens, i, arg)
	if err != nil {
		return nil, err
	}
	stmt.where = where
	if arg+used == 0 {
		return nil, errSQL("update without any parameter")
	}
	return stmt, nil
}

func parseDelete(tokens []string) ([]whereClause, int, error) {
	// delete from name where ...
	if len(tokens) < 4 || tokens[0] != "delete" || tokens[1] != "from" {
		return nil, 0, errSQL("expected DELETE FROM")
	}
	for i, tok := range tokens {
		if tok == "where" {
			return parseWhere(tokens, i, 0)
		}
	}
	return nil, 0, errSQL("DELETE without WHERE is not supported")
}

func parseSelect(tokens []string) (*selectStmt, error) {
	// select cols from name [where ...] [order by col [desc]]
	if len(tokens) < 4 || tokens[0] != "select" {
		return nil, errSQL("expected SELECT")
	}
	stmt := &selectStmt{}
	i := 1
	for tokens[i] != "from" {
		stmt.columns = append(stmt.columns, unquote(tokens[i]))
		i++
	}
	stmt.table = tokens[i+1]
	i += 2
	if i < len(tokens) && tokens[i] == "where" {
		where, used, err := parseWhere(tokens, i, 0)
		if err != nil {
			return nil, err
		}
		stmt.where = where
		i += whereTokenLen(used)
	}
	if i < len(tokens) && tokens[i] == "order" {
		if i+2 >= len(tokens) || tokens[i+1] != "by" {
			return nil, errSQL("expected ORDER BY")
		}
		stmt.orderCol = tokens[i+2]
		if i+3 < len(tokens) && tokens[i+3] == "desc" {
			stmt.orderDesc = true
		}
	}
	return stmt, nil
}

func parseWhere(tokens []string, start, argBase int) ([]whereClause, int, error) {
	if start >= len(tokens) || tokens[start] != "where" {
		return nil, 0, errSQL("expected WHERE")
	}
	var clauses []whereClause
	arg := argBase
	i := start + 1
	for i < len(tokens) && tokens[i] != "order" {
		col := tokens[i]
		if i+2 >= len(tokens) || tokens[i+1] != "=" || tokens[i+2] != "?" {
			return nil, 0, errSQL("only col = ? predicates are supported")
		}
		clauses = append(clauses, whereClause{column: col, arg: arg})
		arg++
		i += 3
		if i < len(tokens) && tokens[i] == "and" {
			i++
		}
	}
	return clauses, arg - argBase, nil
}

func whereTokenLen(used int) int {
	// "where" + 3 tokens per clause + "and" between clauses.
	if used == 0 {
		return 0
	}
	return 1 + used*3 + (used - 1)
}

func unquote(tok string) string {
	return tok
}

func errSQL(msg string) error {
	return &sqlError{msg: "filedrv: " + msg}
}

type sqlError struct{ msg string }

func (e *sqlError) Error() string { return e.msg }

func literalValue(tok string) any {
	raw := strings.TrimPrefix(tok, "'")
	if n, err := strconv.ParseInt(raw, 10, 64); err == nil {
		return n
	}
	if f, err := strconv.ParseFloat(raw, 64); err == nil {
		return f
	}
	if raw == "true" {
		return true
	}
	if raw == "false" {
		return false
	}
	return raw
}
